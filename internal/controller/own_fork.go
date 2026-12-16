package controller

import (
	"context"
	"fmt"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

// A worktree's own server for a database service its base shares with a
// team (own.go): forked, with a copy of the worktree's database.

// forkOwn gives the overlay a server of its own for db on node to, with a
// copy of the worktree's database from the base's server. placeMu is held.
// In mode shared the worktree has no database of its own, so the copy is of
// the base's.
func (c *Controller) forkOwn(ctx context.Context, db, to string) ([]string, error) {
	bs := c.base.proj.Services[db]
	if bs == nil || bs.Database == nil {
		return nil, fmt.Errorf("%s isn't a database server in the base: `shift %s` gives the worktree its own", db, db)
	}
	if bs.Database.Engine != compose.EnginePostgres {
		return nil, fmt.Errorf("%s: moving a worktree's data between servers is Postgres-only for now; %s keeps its data where it is", db, bs.Database.Store().Info().Title)
	}
	if c.forked(db) {
		return nil, fmt.Errorf("this worktree already runs its own %s", db)
	}
	if err := c.validate(ctx, db, to); err != nil {
		return nil, err
	}
	if err := c.ensureDatabases(ctx, []string{db}); err != nil {
		return nil, err
	}
	c.mu.RLock()
	name, _, ok := c.ownDatabase(db)
	c.mu.RUnlock()
	sh, shared := c.sharedOf(db)
	if !ok {
		name = bs.Database.Name
		if shared {
			name = sh.Database
		}
	}
	src := wire.DBStream{Project: c.base.id, Service: db, Database: name, Shared: shared}
	if !shared {
		src.User, src.Password = bs.Database.User, bs.Database.Password
	}
	c.say(Event{Kind: KindFork, Service: db, To: to, Outcome: OutcomeDone}, "%s: this worktree gets its own server on %s, with a copy of %s; its users pause", db, to, name)
	if err := c.stopUsers(ctx, db); err != nil {
		return nil, c.resume(ctx, err)
	}
	dumps, cleanup, err := c.dumpAll(ctx, c.base.placementOf(db), []string{name}, func(string) wire.DBStream { return src })
	defer cleanup()
	if err != nil {
		return nil, c.resume(ctx, err)
	}
	c.mu.Lock()
	c.forks[db] = true
	delete(c.pinned, db)
	c.placement[db] = to
	c.mu.Unlock()
	if err := c.startAlone(ctx, db, to); err != nil {
		return nil, c.undoFork(ctx, db, to, err)
	}
	d := c.proj.Services[db].Database
	if d == nil {
		d = bs.Database
	}
	notes, err := c.restoreAll(ctx, to, dumps, func(string) wire.DBStream {
		return wire.DBStream{Project: c.id, Service: db, Database: d.Name, User: d.User, Password: d.Password}
	})
	if err != nil {
		return notes, c.undoFork(ctx, db, to, err)
	}
	notes = append(notes, fmt.Sprintf("%s stays on the base's server as it was; `team share %s` copies this one back", name, db))
	c.refreshRoutes()
	return notes, c.finishSwitch(ctx, db, fmt.Sprintf("%s: this worktree's own server on %s", db, to))
}

// unforkShared ends the overlay's own server for db, copying its database
// back into the worktree's database on the base's server. placeMu is held.
// If that fails, its own server still runs with its data, so the fork is
// kept.
func (c *Controller) unforkShared(ctx context.Context, db string) ([]string, error) {
	bs := c.base.proj.Services[db]
	if bs == nil || bs.Database == nil {
		return nil, fmt.Errorf("%s isn't a database server in the base", db)
	}
	if bs.Database.Engine != compose.EnginePostgres {
		return nil, fmt.Errorf("%s: moving a worktree's data between servers is Postgres-only for now; %s keeps its data where it is", db, bs.Database.Store().Info().Title)
	}
	if !c.forked(db) {
		return nil, fmt.Errorf("this worktree already uses the base's %s", db)
	}
	d := c.proj.Services[db].Database
	if d == nil {
		d = bs.Database
	}
	from := c.placementOf(db)
	c.say(Event{Kind: KindUnfork, Service: db, Outcome: OutcomeDone}, "%s: going back to the base's server with a copy of this worktree's database; its users pause", db)
	if err := c.stopUsers(ctx, db); err != nil {
		return nil, c.resume(ctx, err)
	}
	dumps, cleanup, err := c.dumpAll(ctx, from, []string{d.Name}, func(n string) wire.DBStream {
		return wire.DBStream{Project: c.id, Service: db, Database: n, User: d.User, Password: d.Password}
	})
	defer cleanup()
	if err != nil {
		return nil, c.resume(ctx, err)
	}
	c.mu.Lock()
	delete(c.forks, db)
	delete(c.built, db)
	c.pinned[db] = true
	name, _, ok := c.ownDatabase(db)
	c.mu.Unlock()
	sh, shared := c.sharedOf(db)
	if !ok {
		name = bs.Database.Name
		if shared {
			name = sh.Database
		}
	}
	dst := wire.DBStream{Project: c.base.id, Service: db, Database: name, Shared: shared}
	if !shared {
		dst.User, dst.Password = bs.Database.User, bs.Database.Password
	}
	notes, err := c.restoreAll(ctx, c.base.placementOf(db), dumps, func(string) wire.DBStream { return dst })
	if err != nil {
		c.mu.Lock()
		c.forks[db] = true
		delete(c.pinned, db)
		c.mu.Unlock()
		return notes, c.resume(ctx, fmt.Errorf("%w; this worktree keeps its own %s", err, db))
	}
	c.mu.Lock()
	if ok {
		c.dbs[db] = name
		c.dbRefs[db] = name
	}
	c.mu.Unlock()
	notes = append(notes, fmt.Sprintf("the worktree's own server's data on %s stays in its volume", from))
	c.refreshRoutes()
	return notes, c.finishSwitch(ctx, db, fmt.Sprintf("%s: back on the base's server, database %s", db, name))
}

// undoFork ends the overlay's own server for db on to after a copy into
// it failed: the worktree goes back to its database on the base's server,
// untouched.
func (c *Controller) undoFork(ctx context.Context, db, to string, err error) error {
	c.mu.Lock()
	delete(c.forks, db)
	delete(c.placement, db)
	delete(c.running, slot(to, db))
	c.mu.Unlock()
	if rerr := c.nodeFor(to).RemoveService(ctx, wire.Ref{Project: c.id, Service: db}); rerr != nil {
		c.problem("%s: stopping it on %s: %v", db, to, rerr)
	}
	return c.resume(ctx, fmt.Errorf("%w; this worktree uses the base's %s again", err, db))
}
