package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/postgres"
	"displacer.sh/displacer/internal/pgadmin"
)

// A database service (x-displacer.database) keeps running once, in the
// base. Each overlay that forks a service using it gets its own database on
// that server (a bucket, a topic prefix: whatever its datastore engine
// keeps), app__<instance> or the engine's form of it, and its forked
// services' environment is rewritten to name it; the server's name and
// port never change. The
// database is created when the first such service starts, kept across
// daemon restarts and `displacer down`, and dropped only when the worktree
// is removed (DropDatabases). An overlay that forks the database service
// itself has its own server instead, and nothing is rewritten.

// Database states in DatabaseStatus.
const (
	DBBase      = "base"       // the base's own database
	DBCreated   = "created"    // the overlay's database exists
	DBNotNeeded = "not needed" // no forked service uses it yet
	DBShared    = "shared"     // mode shared: the overlay uses the base's
	DBOwnServer = "own server" // the overlay forked the server itself
)

// pgMaxIdent is Postgres's identifier limit in bytes (NAMEDATALEN - 1).
const pgMaxIdent = pgadmin.MaxIdent

// OverlayDatabaseName is the overlay instance's database on the base's
// Postgres server: "<base>__<instance>", with characters Postgres would
// need quoted turned into underscores, cut to 63 bytes with a hash suffix
// when longer. Other engines name theirs with Engine.OverlayName.
func OverlayDatabaseName(base, instance string) string { return pgadmin.OverlayName(base, instance) }

func pgSafe(s string) string { return pgadmin.Safe(s) }

// RewriteDatabaseEnv points env at store to instead of from on engine e:
// each variable in keys whose value is from becomes to, and each that e
// rewrites (a postgres:// URL with path /from, say) is rewritten. Other
// variables are left alone.
func RewriteDatabaseEnv(env []string, e datastore.Engine, keys []string, from, to string) []string {
	out := make([]string, len(env))
	for i, kv := range env {
		out[i] = kv
		k, v, ok := strings.Cut(kv, "=")
		if !ok || !slices.Contains(keys, k) {
			continue
		}
		if v == from {
			out[i] = k + "=" + to
			continue
		}
		if nv, ok := e.Rewrite(v, from, to); ok {
			out[i] = k + "=" + nv
		}
	}
	return out
}

// pgEngine is Postgres, for what only Postgres does: teams' shared servers.
var pgEngine datastore.Engine = postgres.Engine{}

// DatabaseStatus is one database server's database as an instance sees it.
type DatabaseStatus struct {
	Service string   `json:"service"` // the database server's service
	Engine  string   `json:"engine"`
	Mode    string   `json:"mode"`
	Name    string   `json:"name"`           // the database this instance's services use
	Base    string   `json:"base,omitempty"` // the base's database, in an overlay
	State   string   `json:"state"`          // base, created, not needed, shared or own server
	Users   []string `json:"users,omitempty"`
	// Team is the team whose server it is on, when it is a team's shared
	// server (shared.go); User is then this owner's role there.
	Team string `json:"team,omitempty"`
	User string `json:"user,omitempty"`
}

// ownDatabase reports the overlay's database on the base's server for the
// database service db, and whether the overlay has one: db declares a
// database in the base too, the overlay doesn't run db itself, and the
// mode isn't shared. c.mu is held.
// When db uses the team's server, the overlay's database is named after the
// owner's database there.
func (c *Controller) ownDatabase(db string) (name string, d *compose.Database, ok bool) {
	if !c.IsOverlay() || c.forks[db] {
		return "", nil, false
	}
	bs := c.base.proj.Services[db]
	if bs == nil || bs.Database == nil {
		return "", nil, false
	}
	d = bs.Database
	if s := c.proj.Services[db]; s != nil && s.Database != nil && s.Database.Mode == compose.ModeShared {
		return "", nil, false
	}
	if d.Mode == compose.ModeShared {
		return "", nil, false
	}
	base := d.Name
	if sh, ok := c.sharedOf(db); ok {
		base = sh.Database
	}
	return d.Store().OverlayName(base, c.ident.Instance), d, true
}

// neededDatabases are the database services whose overlay database a
// forked service uses, so it has to exist. c.mu is held.
func (c *Controller) neededDatabases() []string {
	var out []string
	for _, db := range c.proj.Databases() {
		if _, _, ok := c.ownDatabase(db); !ok {
			continue
		}
		for f := range c.forks {
			if c.proj.UsesDatabase(f, db) {
				out = append(out, db)
				break
			}
		}
	}
	return out
}

// databaseEnv rewrites a service's environment to the databases this
// instance uses: an overlay's own, and on a team's server the owner's
// database and role (shared.go). c.mu is held.
func (c *Controller) databaseEnv(svc string, env []string) []string {
	for _, db := range c.proj.Databases() {
		to, ok := c.dbConnFor(db)
		if !ok || !c.proj.UsesDatabase(svc, db) {
			continue
		}
		d := c.proj.Services[db].Database
		if c.IsOverlay() && c.base.proj.Services[db] != nil && c.base.proj.Services[db].Database != nil {
			d = c.base.proj.Services[db].Database
		}
		env = rewriteConn(env, d, to)
	}
	return env
}

// databases reports every database server's database for status. c.mu is held.
func (c *Controller) databases() []DatabaseStatus {
	var out []DatabaseStatus
	for _, db := range c.proj.Databases() {
		d := c.proj.Services[db].Database
		ds := DatabaseStatus{Service: db, Engine: d.Engine, Mode: d.Mode, Name: d.Name, State: DBBase}
		if sh, ok := c.sharedOf(db); ok && (!c.IsOverlay() || !c.forks[db]) {
			ds.Name, ds.Team, ds.User = sh.Database, sh.Team, sh.User
		}
		for _, u := range c.proj.DatabaseUsers(db) {
			if !c.IsOverlay() || c.forks[u] {
				ds.Users = append(ds.Users, u)
			}
		}
		if c.IsOverlay() {
			ds.Base = ds.Name
			name, _, own := c.ownDatabase(db)
			switch {
			case c.forks[db]:
				ds.State = DBOwnServer
			case !own:
				ds.State = DBShared
			case c.dbs[db] != "":
				ds.Name, ds.State = name, DBCreated
			default:
				ds.Name, ds.State = name, DBNotNeeded
			}
		}
		out = append(out, ds)
	}
	return out
}

// DatabaseEnv is what the worktree's env file should say about this
// instance's databases, for a dev server or test runner on the host:
// SW_DB_<SERVICE>=<database> for each, and a client URL (on localhost, at
// the server's published port) in its engine's variable (DATABASE_URL,
// REDIS_URL…) for the first of each engine variable that publishes one. An
// overlay's database exists once a forked service uses it, or after
// EnsureDatabases.
// A base leaves out a team service's database, since that's main's and
// members have a role only on its copies.
func (c *Controller) DatabaseEnv() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out, urls []string
	seen := map[string]bool{}
	for _, ds := range c.databases() {
		if !c.IsOverlay() && c.teamService(ds.Service) {
			continue
		}
		ref := ds.Name
		if r := c.dbRefs[ds.Service]; r != "" && c.IsOverlay() && ds.State == DBCreated {
			ref = r
		}
		key := "SW_DB_" + strings.ToUpper(pgSafe(ds.Service))
		out = append(out, key+"="+ref)
		d := c.proj.Services[ds.Service].Database
		eng := d.Store()
		port := c.dbHostPort(ds.Service, ds.State == DBOwnServer)
		if port == 0 {
			continue
		}
		cfg := d.Config()
		if sh, ok := c.sharedOf(ds.Service); ok && ds.Team != "" {
			cfg.User, cfg.Password = sh.User, sh.Password
		}
		for _, kv := range eng.HostEnv(cfg, port, ref) {
			k, _, _ := strings.Cut(kv, "=")
			if !seen[k] {
				seen[k] = true
				urls = append(urls, kv)
			}
		}
	}
	return append(out, urls...)
}

// databaseEnvVars puts DatabaseEnv in the instance's env file.
func databaseEnvVars(_ context.Context, c *Controller) ([]EnvVar, error) {
	var out []EnvVar
	for _, line := range c.DatabaseEnv() {
		k, v, _ := strings.Cut(line, "=")
		out = append(out, EnvVar{Name: k, Value: v})
	}
	return out, nil
}

// dbHostPort is the localhost port the database server db is reached on
// from the host: the base's published port, or the overlay's allocated one
// when it runs its own server. c.mu is held.
func (c *Controller) dbHostPort(db string, own bool) int {
	if !c.IsOverlay() || !own {
		src := c.proj
		if c.IsOverlay() {
			src = c.base.proj
		}
		for _, pm := range src.Services[db].Published {
			return pm.Host
		}
		return 0
	}
	for _, pm := range c.proj.Services[db].Published {
		if hp := c.hostPorts[fmt.Sprintf("%s:%d", db, pm.Container)]; hp != 0 {
			return hp
		}
	}
	return 0
}
