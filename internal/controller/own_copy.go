package controller

import (
	"context"
	"fmt"
	"os"

	"displacer.sh/displacer/internal/wire"
)

// The steps own.go and own_fork.go share: pause what uses a database
// server, copy its databases through this machine, start again.

// stopUsers stops this instance's running services that use db, so
// nothing writes while its databases are copied; reconcile starts them.
func (c *Controller) stopUsers(ctx context.Context, db string) error {
	c.mu.RLock()
	var stop []string
	for sl := range c.running {
		if _, svc := splitSlot(sl); c.proj.UsesDatabase(svc, db) {
			stop = append(stop, sl)
		}
	}
	c.mu.RUnlock()
	for _, sl := range stop {
		n, svc := splitSlot(sl)
		if err := c.nodeFor(n).RemoveService(ctx, wire.Ref{Project: c.id, Service: svc}); err != nil {
			return fmt.Errorf("stop %s on %s: %w", svc, n, err)
		}
		c.mu.Lock()
		delete(c.running, sl)
		c.mu.Unlock()
	}
	return nil
}

// resume brings the stopped users back after a failure, and returns err.
func (c *Controller) resume(ctx context.Context, err error) error {
	if rerr := c.reconcile(ctx); rerr != nil {
		c.problem("restarting after the failure: %v", rerr)
	}
	return err
}

// startAlone starts db's real container on n before anything that uses it,
// so its databases can be filled first.
func (c *Controller) startAlone(ctx context.Context, db, n string) error {
	c.setBusy(db, "starting on "+n)
	err := c.start(ctx, db, n)
	c.setBusy(db, "")
	if err != nil {
		return fmt.Errorf("start your own %s on %s: %w", db, n, err)
	}
	c.mu.Lock()
	c.running[slot(n, db)] = true
	delete(c.applied, slot(n, db))
	c.mu.Unlock()
	return nil
}

// finishSwitch starts everything again and records the instance's state.
func (c *Controller) finishSwitch(ctx context.Context, db, msg string) error {
	if err := c.reconcile(ctx); err != nil {
		return err
	}
	if err := c.saveState(); err != nil {
		return err
	}
	c.RefreshEnv(ctx)
	c.event("%s", msg)
	return nil
}

// dump is one database dumped to a temporary file.
type dump struct {
	name, path string
	size       int64
}

// dumpAll dumps each database from node n to a temporary file: all of them
// finish before anything changes. cleanup removes the files.
func (c *Controller) dumpAll(ctx context.Context, n string, names []string, src func(string) wire.DBStream) ([]dump, func(), error) {
	var out []dump
	cleanup := func() {
		for _, d := range out {
			_ = os.Remove(d.path)
		}
	}
	for _, name := range names {
		f, err := os.CreateTemp("", "displacer-db-*.dump")
		if err != nil {
			return out, cleanup, err
		}
		out = append(out, dump{name: name, path: f.Name()})
		err = c.nodeFor(n).DumpDB(ctx, src(name), f)
		if fi, serr := f.Stat(); serr == nil {
			out[len(out)-1].size = fi.Size()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return out, cleanup, fmt.Errorf("dump %s on %s: %w", name, n, err)
		}
	}
	return out, cleanup, nil
}

// restoreAll restores each dump on node n into the database dst names.
func (c *Controller) restoreAll(ctx context.Context, n string, dumps []dump, dst func(string) wire.DBStream) ([]string, error) {
	var notes []string
	for _, d := range dumps {
		p := dst(d.name)
		f, err := os.Open(d.path)
		if err != nil {
			return notes, err
		}
		res, err := c.nodeFor(n).RestoreDB(ctx, p, f)
		_ = f.Close()
		if err != nil {
			return notes, fmt.Errorf("restore %s into %s on %s: %w", d.name, p.Database, n, err)
		}
		c.say(Event{Kind: KindDatabase, To: n}, "copied %s into %s on %s (%s)", d.name, p.Database, n, HumanBytes(d.size))
		if res.Kept != "" {
			notes = append(notes, fmt.Sprintf("%s held data already: kept as %s", p.Database, res.Kept))
		}
	}
	return notes, nil
}

// followDatabase restarts the overlays' services that use db after the
// base's server for it changed: their database names and role changed.
// Each overlay forgets its database for db, which is made (or found) again
// under its name on the new server.
func (c *Controller) followDatabase(ctx context.Context, db string) {
	c.mu.RLock()
	list := make([]*Controller, 0, len(c.overlays))
	for o := range c.overlays {
		list = append(list, o)
	}
	c.mu.RUnlock()
	for _, o := range list {
		if o.forked(db) {
			continue
		}
		o.placeMu.Lock()
		o.mu.Lock()
		delete(o.dbs, db)
		o.mu.Unlock()
		if err := o.stopUsers(ctx, db); err != nil {
			o.event("following the base's %s: %v", db, err)
		}
		if err := o.reconcile(ctx); err != nil {
			o.event("following the base's %s: %v", db, err)
		}
		_ = o.saveState()
		o.RefreshEnv(ctx)
		o.placeMu.Unlock()
	}
}

// isOwnChoice reports whether svc is a team-shared service this person
// runs a server of their own for: opted out in the base, or forked in a
// worktree whose base shares it.
func (c *Controller) isOwnChoice(svc string) bool {
	if c.IsOverlay() {
		return c.forks[svc] && c.base.defaults.Shared(svc)
	}
	return c.own[svc] && c.defaults.Shared(svc)
}
