package controller

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/wire"
)

// A base's database service marked `share: team` in .displacer.yaml uses
// the team's server on the agent it is placed on, if this daemon is on a
// team there. The agent runs the server,
// keeps its superuser, and gives this owner a role and a database of their
// own; this controller points the services using it at those
// (sharedEnvKeys) and makes worktrees' databases through the agent, since
// members can't exec into the team's server. Placed on this machine, or on
// an agent where this daemon has no team, it runs as the owner's own.

// sharedUserKeys and sharedPasswordKeys name the role and password: the
// same variables as DefaultDatabaseEnv names the database, rewritten in the
// services that use a shared server.
var (
	sharedUserKeys     = []string{"POSTGRES_USER", "PGUSER", "DB_USER", "DATABASE_USER"}
	sharedPasswordKeys = []string{"POSTGRES_PASSWORD", "PGPASSWORD", "DB_PASSWORD", "DATABASE_PASSWORD"}
)

// dbConn is what a service's environment should name for a database
// server: a database, and for a shared server the owner's role.
type dbConn struct {
	Name     string
	User     string // "" keeps the compose file's
	Password string
}

// sharedOf is this base's (or an overlay's base's) team server for the
// database service db, if it uses one.
func (c *Controller) sharedOf(db string) (wire.SharedServer, bool) {
	b := c
	if c.IsOverlay() {
		b = c.base
	}
	b.sharedMu.Lock()
	defer b.sharedMu.Unlock()
	s, ok := b.shared[db]
	return s, ok && s.Team != ""
}

// wantsShared reports whether the base shares db: marked share: team, with
// an x-displacer.database to give each member their own.
func (c *Controller) wantsShared(db string) bool {
	s := c.proj.Services[db]
	return !c.IsOverlay() && c.defaults.Shared(db) && s != nil && s.Database != nil && s.Database.Engine == compose.EnginePostgres && !c.ownedHere(db) && !c.teamOwned(db)
}

// teamOwned reports whether db is the team's base's.
func (c *Controller) teamOwned(db string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.teamService(db)
}

// ownedHere reports whether this person opted out of sharing db (own.go).
func (c *Controller) ownedHere(db string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.own[db]
}

// ensureShared is reconcile's first step after names resolve: each shared
// database service placed on an agent asks it for the team's server (the
// agent starts it if it isn't running) before anything that uses it
// starts, so their environment names the owner's role. When a service
// starts or stops sharing, the services using it are restarted with the
// new environment.
// The team's server counts as running in its slot, since this machine never
// starts or stops it, and a proxy in that slot is removed because it would
// answer to the same name.
func (c *Controller) ensureShared(ctx context.Context, p plan) error {
	for _, db := range c.proj.Databases() {
		if !c.wantsShared(db) {
			continue
		}
		n := p.placement[db]
		var got wire.SharedServer
		if n != c.localName() && !c.skip(n, nil) {
			d := c.proj.Services[db].Database
			spec := c.serviceSpec(db)
			spec.Secrets = nil // the agent sets the shared server's password itself
			spec, err := c.gateSpec(ctx, n, spec)
			if err != nil {
				return err
			}
			res, err := c.nodeFor(n).UseShared(ctx, wire.SharedParams{Spec: spec,
				Engine: d.Engine, Database: d.Name, User: d.User})
			var fe *wire.FeatureError
			switch {
			case errors.As(err, &fe):
				res.Note = fe.Error()
			case errors.Is(err, ErrUnsupported):
				res.Note = "the agent " + n + " predates teams; redeploy it"
			case err != nil:
				return err
			}
			got = res
		}
		c.sharedMu.Lock()
		prev := c.shared[db]
		c.shared[db] = got
		c.sharedMu.Unlock()
		if got.Team != "" {
			sl := slot(n, db)
			c.mu.Lock()
			proxied := c.applied[sl] != ""
			c.running[sl] = true
			delete(c.applied, sl)
			c.mu.Unlock()
			if proxied || got != prev {
				if err := c.nodeFor(n).RemoveProxy(ctx, wire.Ref{Project: c.id, Service: db}); err != nil {
					return err
				}
			}
		}
		if got == prev {
			continue
		}
		switch {
		case got.Team != "":
			c.event("%s: using team %s's server on %s as role %s, database %s", db, got.Team, n, got.User, got.Database)
		case got.Note != "":
			c.event("%s: running your own server: %s", db, got.Note)
		case prev.Team != "":
			c.event("%s: no longer on team %s's server (your databases stay there); running your own on %s", db, prev.Team, n)
		}
		c.mu.Lock()
		if prev.Team != "" && got.Team == "" {
			delete(c.running, slot(n, db))
		}
		for _, u := range c.proj.DatabaseUsers(db) {
			for sl := range c.running {
				if _, svc := splitSlot(sl); svc == u {
					delete(c.running, sl)
				}
			}
		}
		c.mu.Unlock()
	}
	return nil
}

// sharedMove is what a move of svc to node to means for a team's server.
// Volumes aren't carried onto one: the team's server has its own volume
// and each member's data is a database in it. So a move onto a team's
// server starts from the member's databases there, and the note says so;
// their own server's volume stays where it was. (A move off one is a
// `team own`: own.go.)
func (c *Controller) sharedMove(ctx context.Context, svc, to string, opts *PlaceOptions) string {
	if !c.wantsShared(svc) || c.placementOf(svc) == to {
		return ""
	}
	if to == c.localName() {
		return ""
	}
	if t, err := c.nodeFor(to).Team(ctx); err == nil && t != "" {
		opts.Fresh = true
		return fmt.Sprintf("%s joins team %s's server on %s with a database of your own; your data here isn't copied (its volumes stay)", svc, t, to)
	}
	return ""
}

// dbConnFor is what the services using db should name, and whether that
// differs from the compose file: a shared server's owner database and
// role, or an overlay's own database. c.mu is held.
func (c *Controller) dbConnFor(db string) (dbConn, bool) {
	sh, shared := c.sharedOf(db)
	if !c.IsOverlay() {
		if !shared {
			return dbConn{}, false
		}
		return dbConn{Name: sh.Database, User: sh.User, Password: sh.Password}, true
	}
	if c.forks[db] {
		return dbConn{}, false
	}
	name, _, own := c.ownDatabase(db)
	switch {
	case shared && own:
		return dbConn{Name: name, User: sh.User, Password: sh.Password}, true
	case shared:
		return dbConn{Name: sh.Database, User: sh.User, Password: sh.Password}, true
	case own:
		if ref := c.dbRefs[db]; ref != "" {
			name = ref
		}
		return dbConn{Name: name}, true
	}
	return dbConn{}, false
}

// rewriteConn points env at to instead of database d: names as
// RewriteDatabaseEnv does, and for a shared server the user and password
// variables and the user and password in postgres:// URLs.
func rewriteConn(env []string, d *compose.Database, to dbConn) []string {
	out := RewriteDatabaseEnv(env, d.Store(), d.Env, d.Name, to.Name)
	if to.User == "" {
		return out
	}
	for i, kv := range out {
		k, v, ok := strings.Cut(kv, "=")
		switch {
		case !ok:
		case slices.Contains(sharedUserKeys, k) && v == d.User:
			out[i] = k + "=" + to.User
		case slices.Contains(sharedPasswordKeys, k) && v == d.Password:
			out[i] = k + "=" + to.Password
		case slices.Contains(d.Env, k):
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.User == nil || u.User.Username() != d.User {
				continue
			}
			u.User = url.UserPassword(to.User, to.Password)
			out[i] = k + "=" + u.String()
		}
	}
	return out
}

// RewriteCredentials points env at database d's server with user and
// password instead of the compose file's, and its database name as is: a
// team base's services, run against the agent's superuser password.
func RewriteCredentials(env []string, d *compose.Database, user, password string) []string {
	return rewriteConn(env, d, dbConn{Name: d.Name, User: user, Password: password})
}

// dbAdmin makes and drops worktrees' databases on one of the base's
// database servers: with psql in its container when it is the owner's
// own, through the agent when it is a team's.
type dbAdmin interface {
	base() string // the database worktrees' copies are named after
	list(ctx context.Context) ([]string, error)
	create(ctx context.Context, name, instance string) (datastore.Store, error)
	drop(ctx context.Context, name string) error
}

// admin is db's dbAdmin. c is the base.
func (c *Controller) admin(db string, d *compose.Database) dbAdmin {
	if sh, ok := c.sharedOf(db); ok {
		return sharedAdmin{c: c, db: db, d: d, sh: sh}
	}
	return ownAdmin{c: c, db: db, d: d}
}

type ownAdmin struct {
	c  *Controller
	db string
	d  *compose.Database
}

func (a ownAdmin) base() string { return a.d.Name }
func (a ownAdmin) list(ctx context.Context) ([]string, error) {
	return a.c.store(a.db, a.d).List(ctx)
}
func (a ownAdmin) create(ctx context.Context, name, _ string) (datastore.Store, error) {
	return a.c.createDatabase(ctx, a.db, a.d, name)
}
func (a ownAdmin) drop(ctx context.Context, name string) error {
	return a.c.store(a.db, a.d).Drop(ctx, name)
}

type sharedAdmin struct {
	c  *Controller
	db string
	d  *compose.Database
	sh wire.SharedServer
}

func (a sharedAdmin) call(ctx context.Context, p wire.SharedDatabaseParams) (wire.SharedDatabase, error) {
	p.Project, p.Service = a.c.id, a.db
	return a.c.nodeFor(a.c.placementOf(a.db)).SharedDatabase(ctx, p)
}
func (a sharedAdmin) base() string { return a.sh.Database }
func (a sharedAdmin) list(ctx context.Context) ([]string, error) {
	res, err := a.call(ctx, wire.SharedDatabaseParams{Op: wire.SharedList})
	return res.Databases, err
}

// create makes a worktree's database on the team's server. It holds dbMu,
// as for the owner's own server, since prune holds it while it lists and
// drops.
func (a sharedAdmin) create(ctx context.Context, name, instance string) (datastore.Store, error) {
	a.c.dbMu.Lock()
	defer a.c.dbMu.Unlock()
	res, err := a.call(ctx, wire.SharedDatabaseParams{Op: wire.SharedCreate, Instance: instance,
		Mode: a.d.Mode, MaxAge: int64(a.c.templateMaxAge)})
	return datastore.Store{Ref: name, Created: res.Created}, err
}
func (a sharedAdmin) drop(ctx context.Context, name string) error {
	_, err := a.call(ctx, wire.SharedDatabaseParams{Op: wire.SharedDrop, Name: name})
	return err
}
