package controller

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Opting out of the team's server. A person may need a server of their
// own for a service the team shares (a load test makes a noisy neighbour):
// `team own db [NODE]` runs one, on the same agent or another, starting
// from a copy of their databases on the team's server; `team share db`
// goes back, copying them into their databases there. The choice is the
// person's, not the team's: it is saved in the instance's state.json, never
// in .displacer.yaml. In a worktree it forks the database service onto a
// server of the worktree's own, with a copy of the worktree's database, so
// a load-test branch can have one while the base stays shared.
//
// Either way it is a move with a pause, like a volume move: the services
// using the server stop, each database is dumped from the old server
// (through this machine, to a temporary file, so a failed dump changes
// nothing) and restored into the new one, then they start again pointed at
// it. A database that was already there is kept aside as
// <name>_kept_<time>, the newer copy winning, as going online does with
// volumes. Nothing is dropped from the server left: it is the older copy.

// placeOwnOrShared is Place with Own or Shared. Callers hold no locks.
func (c *Controller) placeOwnOrShared(ctx context.Context, svc, to string, opts PlaceOptions) (PlaceResult, error) {
	if opts.Own && opts.Shared {
		return PlaceResult{}, errors.New("--own or --team, not both")
	}
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	t0 := time.Now()
	res := PlaceResult{Service: svc, From: c.placementOf(svc), To: to}
	if c.IsOverlay() && !c.forked(svc) {
		res.From = c.base.placementOf(svc)
	}
	var notes []string
	var err error
	switch {
	case c.IsOverlay() && opts.Own:
		notes, err = c.forkOwn(ctx, svc, to)
	case c.IsOverlay():
		notes, err = c.unforkShared(ctx, svc)
		res.To = c.base.placementOf(svc)
	case opts.Own:
		notes, err = c.goOwn(ctx, svc, to)
	default:
		notes, err = c.goShared(ctx, svc, to)
	}
	res.Notes = notes
	res.Duration = time.Since(t0).Round(time.Millisecond).String()
	if err != nil {
		c.problem("%s: %v", svc, err)
		return res, err
	}
	if !c.IsOverlay() {
		c.followDatabase(ctx, svc)
	}
	return res, nil
}

// goOwn moves the base's svc off the team's server onto a server of this
// person's own on node to, with a copy of their databases. placeMu is held.
// Removing the service from the team's server is what unbinds it there.
func (c *Controller) goOwn(ctx context.Context, db, to string) ([]string, error) {
	sh, ok := c.sharedOf(db)
	if !ok {
		return nil, fmt.Errorf("%s isn't on a team's server; `shift %s %s` moves it", db, db, to)
	}
	d := c.proj.Services[db].Database
	from := c.placementOf(db)
	branches, err := c.admin(db, d).list(ctx)
	if err != nil {
		return nil, fmt.Errorf("list your databases on team %s's server: %w", sh.Team, err)
	}
	names := []string{sh.Database}
	for _, n := range branches {
		if !strings.Contains(n, "_kept_") {
			names = append(names, n)
		}
	}
	c.say(Event{Kind: KindFork, Service: db, To: to, Outcome: OutcomeDone}, "%s: leaving team %s's server for your own on %s, with a copy of %d database(s); its users pause", db, sh.Team, to, len(names))
	c.setBusy(db, "going own on "+to)
	defer c.setBusy(db, "")
	if err := c.stopUsers(ctx, db); err != nil {
		return nil, c.resume(ctx, err)
	}
	dumps, cleanup, err := c.dumpAll(ctx, from, names, func(n string) wire.DBStream {
		return wire.DBStream{Project: c.id, Service: db, Database: n, Shared: true}
	})
	defer cleanup()
	if err != nil {
		return nil, c.resume(ctx, err)
	}

	c.mu.Lock()
	c.own[db] = true
	c.placement[db] = to
	delete(c.running, slot(from, db))
	c.mu.Unlock()
	c.sharedMu.Lock()
	c.shared[db] = wire.SharedServer{}
	c.sharedMu.Unlock()
	if err := c.saveState(); err != nil {
		return nil, err
	}
	if err := c.nodeFor(from).RemoveService(ctx, wire.Ref{Project: c.id, Service: db}); err != nil {
		return nil, c.undoSwitch(ctx, db, from, to, false, fmt.Errorf("leave team %s's server: %w", sh.Team, err))
	}
	if err := c.startAlone(ctx, db, to); err != nil {
		return nil, c.undoSwitch(ctx, db, from, to, false, err)
	}
	notes, err := c.restoreAll(ctx, to, dumps, func(n string) wire.DBStream {
		return wire.DBStream{Project: c.id, Service: db, Database: d.Name + strings.TrimPrefix(n, sh.Database), User: d.User, Password: d.Password}
	})
	if err != nil {
		return notes, c.undoSwitch(ctx, db, from, to, false, err)
	}
	notes = append(notes, fmt.Sprintf("your databases on team %s's server are left as they were; `team share %s` copies these back", sh.Team, db))
	return notes, c.finishSwitch(ctx, db, fmt.Sprintf("%s: now your own server on %s", db, to))
}

// goShared moves the base's svc from a server of this person's own back
// to the team's on node to, copying their databases into theirs there.
// placeMu is held.
func (c *Controller) goShared(ctx context.Context, db, to string) ([]string, error) {
	s := c.proj.Services[db]
	if !c.defaults.Shared(db) || s.Database == nil {
		return nil, fmt.Errorf("%s isn't shared with a team: mark it share: team in %s", db, "the project's .displacer.yaml")
	}
	if !c.ownedHere(db) {
		return nil, fmt.Errorf("%s already uses the team's server where you're on one; `team own %s` opts out", db, db)
	}
	if to == c.localName() {
		return nil, fmt.Errorf("a team's server runs on an agent, not this machine: `team share %s AGENT`", db)
	}
	if t, err := c.nodeFor(to).Team(ctx); err != nil {
		return nil, fmt.Errorf("ask %s for its team: %w", to, err)
	} else if t == "" {
		return nil, fmt.Errorf("%s isn't in a team", to)
	}
	d := s.Database
	from := c.placementOf(db)
	all, err := c.admin(db, d).list(ctx)
	if err != nil {
		return nil, fmt.Errorf("list your databases on %s: %w", from, err)
	}
	var names []string
	for _, n := range all {
		if (n == d.Name || strings.HasPrefix(n, d.Name+"__")) && !strings.Contains(n, "_kept_") {
			names = append(names, n)
		}
	}
	c.say(Event{Kind: KindUnfork, Service: db, To: to, Outcome: OutcomeDone}, "%s: going back to the team's server on %s with a copy of %d database(s); its users pause", db, to, len(names))
	c.setBusy(db, "going back to the team's server")
	defer c.setBusy(db, "")
	if err := c.stopUsers(ctx, db); err != nil {
		return nil, c.resume(ctx, err)
	}
	dumps, cleanup, err := c.dumpAll(ctx, from, names, func(n string) wire.DBStream {
		return wire.DBStream{Project: c.id, Service: db, Database: n, User: d.User, Password: d.Password}
	})
	defer cleanup()
	if err != nil {
		return nil, c.resume(ctx, err)
	}

	c.mu.Lock()
	delete(c.own, db)
	c.placement[db] = to
	c.mu.Unlock()
	if err := c.saveState(); err != nil {
		return nil, err
	}
	if err := c.ensureShared(ctx, c.plan()); err != nil {
		return nil, c.undoSwitch(ctx, db, from, to, true, err)
	}
	sh, ok := c.sharedOf(db)
	if !ok {
		return nil, c.undoSwitch(ctx, db, from, to, true, fmt.Errorf("the team's server on %s wasn't available", to))
	}
	notes, err := c.restoreAll(ctx, to, dumps, func(n string) wire.DBStream {
		return wire.DBStream{Project: c.id, Service: db, Database: sh.Database + strings.TrimPrefix(n, d.Name), Shared: true}
	})
	if err != nil {
		return notes, c.undoSwitch(ctx, db, from, to, true, err)
	}
	notes = append(notes, fmt.Sprintf("your own server's data on %s stays in its volume", from))
	return notes, c.finishSwitch(ctx, db, fmt.Sprintf("%s: back on team %s's server on %s", db, sh.Team, to))
}

// undoSwitch puts the base's db back where it was after a copy failed:
// the server it left still holds the data, untouched. own is what it was.
func (c *Controller) undoSwitch(ctx context.Context, db, from, to string, own bool, err error) error {
	c.mu.Lock()
	if own {
		c.own[db] = true
	} else {
		delete(c.own, db)
	}
	c.placement[db] = from
	delete(c.running, slot(to, db))
	c.mu.Unlock()
	if own {
		c.sharedMu.Lock()
		c.shared[db] = wire.SharedServer{}
		c.sharedMu.Unlock()
	}
	if rerr := c.nodeFor(to).RemoveService(ctx, wire.Ref{Project: c.id, Service: db}); rerr != nil {
		c.problem("%s: stopping it on %s: %v", db, to, rerr)
	}
	if serr := c.saveState(); serr != nil {
		c.problem("%s: %v", db, serr)
	}
	return c.resume(ctx, fmt.Errorf("%w; %s is back where it was, with its data", err, db))
}
