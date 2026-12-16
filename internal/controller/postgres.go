package controller

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/wire"
)

// Postgres work runs as psql (and pg_dump/pg_restore) inside the base's
// database container, on whichever node runs it, so displacer needs no
// driver, no credentials beyond the container's own, and no extra ports.
//
// copy: CREATE DATABASE … TEMPLATE needs a source nobody is connected to,
// and the base's app always is. So copies come from <name>_template, a
// snapshot of the base's database made with pg_dump and pg_restore, which
// read a consistent view without disconnecting anyone. The snapshot is
// refreshed when a copy is made and it is older than TemplateMaxAge, so
// worktrees made close together share one dump and none starts from data
// older than that. The copy itself is Postgres's own file copy (STRATEGY
// FILE_COPY on 15+, a clone on 18 with file_copy_method = clone).

// EnsureDatabases creates the overlay's databases that forked services (or
// a dev server using DatabaseEnv) need and that don't exist yet. An
// existing database is kept as it is: copies are made once per worktree.
func (c *Controller) EnsureDatabases(ctx context.Context) error {
	if !c.IsOverlay() {
		return nil
	}
	c.mu.RLock()
	var dbs []string
	for _, db := range c.proj.Databases() {
		if _, _, ok := c.ownDatabase(db); ok {
			dbs = append(dbs, db)
		}
	}
	c.mu.RUnlock()
	return c.ensureDatabases(ctx, dbs)
}

// ensureNeededDatabases is reconcile's step: the databases forked services use.
func (c *Controller) ensureNeededDatabases(ctx context.Context, _ plan) error {
	if !c.IsOverlay() {
		return nil
	}
	c.mu.RLock()
	dbs := c.neededDatabases()
	c.mu.RUnlock()
	return c.ensureDatabases(ctx, dbs)
}

func (c *Controller) ensureDatabases(ctx context.Context, dbs []string) error {
	for _, db := range dbs {
		c.mu.RLock()
		name, d, ok := c.ownDatabase(db)
		done := c.dbs[db] == name && c.dbRefs[db] != ""
		c.mu.RUnlock()
		if !ok || done {
			continue
		}
		c.setBusy(db, "creating database "+name)
		st, err := c.base.admin(db, d).create(ctx, name, c.ident.Instance)
		c.setBusy(db, "")
		if err != nil {
			return fmt.Errorf("database %s: %w", name, err)
		}
		c.mu.Lock()
		c.dbs[db] = name
		c.dbRefs[db] = st.Ref
		c.mu.Unlock()
		if st.Created {
			c.say(Event{Kind: KindDatabase, Service: db}, "%s: created database %s (%s)", db, name, d.Mode)
		}
	}
	return nil
}

// DropDatabases drops the overlay's databases on the base's server. The
// daemon calls it only when the worktree is gone for good, never on a
// restart or `displacer down`, which keep the worktree's data.
func (c *Controller) DropDatabases(ctx context.Context) error {
	if !c.IsOverlay() {
		return nil
	}
	var errs []error
	for _, db := range c.proj.Databases() {
		c.mu.RLock()
		name, d, ok := c.ownDatabase(db)
		c.mu.RUnlock()
		if !ok {
			continue
		}
		if err := c.base.admin(db, d).drop(ctx, name); err != nil {
			errs = append(errs, fmt.Errorf("drop database %s: %w", name, err))
			continue
		}
		c.mu.Lock()
		delete(c.dbs, db)
		delete(c.dbRefs, db)
		c.mu.Unlock()
		c.say(Event{Kind: KindDatabase, Service: db}, "%s: dropped database %s", db, name)
	}
	return errors.Join(errs...)
}

// storeWait is how long a store's server may take to take commands before
// a worktree's store is made on it.
const storeWait = 2 * time.Minute

// createDatabase creates name on the base's server db unless it exists,
// and returns it. c is the base.
// It holds dbMu, so a base refreshes one template at a time.
func (c *Controller) createDatabase(ctx context.Context, db string, d *compose.Database, name string) (datastore.Store, error) {
	c.dbMu.Lock()
	defer c.dbMu.Unlock()
	from := ""
	if d.Mode == compose.ModeCopy {
		from = d.Name
	}
	a := c.store(db, d)
	wctx, cancel := context.WithTimeout(ctx, storeWait)
	err := a.Wait(wctx)
	cancel()
	if err != nil {
		return datastore.Store{}, fmt.Errorf("%s isn't ready: %w", db, err)
	}
	return a.Create(ctx, name, from)
}

// storePort is the port clients reach db's server on: the service's own
// that matches the engine's, else its first, else the engine's.
func storePort(s *compose.Service, info datastore.Info) int {
	if s == nil || len(s.Ports) == 0 || slices.Contains(s.Ports, info.Port) {
		return info.Port
	}
	return s.Ports[0]
}

// store is the base's data store server db, administered by its engine
// from inside its container or over its ports. c is the base.
func (c *Controller) store(db string, d *compose.Database) datastore.Admin {
	s := c.proj.Services[db]
	env := func(string) string { return "" }
	if s != nil {
		env = s.EnvValue
	}
	return d.Store().Admin(datastore.Server{
		Config: d.Config(),
		Port:   storePort(s, d.Store().Info()),
		Env:    env,
		Exec: func(ctx context.Context, cmd []string, env ...string) (string, error) {
			return c.exec(ctx, db, cmd, env...)
		},
		Dial: func(ctx context.Context, port int) (net.Conn, error) {
			return c.nodeFor(c.placementOf(db)).Dial(ctx, c.id, db, port)
		},
		MaxAge: c.templateMaxAge,
		Note: func(msg string) {
			c.say(Event{Kind: KindDatabase, Service: db}, "%s: %s", db, msg)
		},
	})
}

// exec runs cmd in the base's container for svc, wherever it runs. c is the base.
func (c *Controller) exec(ctx context.Context, svc string, cmd []string, env ...string) (string, error) {
	n := c.placementOf(svc)
	res, err := c.nodeFor(n).Exec(ctx, wire.ExecParams{Project: c.id, Service: svc, Cmd: cmd, Env: env})
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		return "", fmt.Errorf("%s on %s exited %d: %s", cmd[0], n, res.ExitCode, msg)
	}
	return strings.TrimSpace(res.Stdout), nil
}
