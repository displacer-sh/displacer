// Package postgres is the Postgres engine: a database per worktree on the
// base's server, copied from a template that pgadmin refreshes by dump and
// restore, since Postgres can't copy a database its app is connected to.
package postgres

import (
	"context"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/pgadmin"
)

// Engine is Postgres.
type Engine struct{}

var schemes = []string{"postgres", "postgresql"}

// Info implements datastore.Engine.
func (Engine) Info() datastore.Info {
	return datastore.Info{
		Name: "postgres", Title: "Postgres", Kind: datastore.KindSQL,
		Images: []string{"postgres", "postgis/postgis", "pgvector/pgvector", "bitnami/postgresql",
			"timescale/timescaledb", "timescale/timescaledb-ha", "supabase/postgres"},
		Port: 5432, Unit: "database",
		Modes: []string{datastore.ModeCopy, datastore.ModeFresh},
		Env:   []string{"POSTGRES_DB", "PGDATABASE", "DATABASE_URL", "DB_NAME"},
	}
}

// Defaults reads the variables the postgres image does: POSTGRES_USER
// (else postgres), POSTGRES_DB (else the user), POSTGRES_PASSWORD.
func (Engine) Defaults(env, _ datastore.Env) datastore.Config {
	c := datastore.Config{User: env("POSTGRES_USER"), Name: env("POSTGRES_DB"), Password: env("POSTGRES_PASSWORD")}
	if c.User == "" {
		c.User = "postgres"
	}
	if c.Name == "" {
		c.Name = c.User
	}
	return c
}

// OverlayName is "<base>__<instance>", cut to 63 bytes with a hash.
func (Engine) OverlayName(base, instance string) string { return pgadmin.OverlayName(base, instance) }

// Owns reports whether name is a worktree's database of base, never its
// template or one a move kept aside.
func (Engine) Owns(base, name string) bool {
	return name != pgadmin.TemplateName(base) && datastore.OwnsJoined(base, name, "_", pgadmin.MaxIdent)
}

// Rewrite points a postgres:// URL's path at to.
func (Engine) Rewrite(value, from, to string) (string, bool) {
	return datastore.RewriteURLPath(value, schemes, from, to)
}

// HostEnv is DATABASE_URL, a postgres:// URL.
func (Engine) HostEnv(c datastore.Config, port int, ref string) []string {
	return []string{"DATABASE_URL=" + datastore.LocalURL("postgres", c, port, ref)}
}

// Admin runs psql in the server's container, over TCP on loopback: the
// server the image runs during first-run setup listens only on its socket,
// so answering there means the real one is up.
func (Engine) Admin(s datastore.Server) datastore.Admin {
	return admin{s: s, pg: pgadmin.Server{User: s.User, Password: s.Password, Host: "127.0.0.1",
		Exec: pgadmin.Exec(s.Exec), Stream: pgadmin.Stream(s.Stream)}}
}

type admin struct {
	s  datastore.Server
	pg pgadmin.Server
}

func (a admin) Wait(ctx context.Context) error { return a.pg.Wait(ctx) }

func (a admin) List(ctx context.Context) ([]string, error) {
	out, err := a.pg.Psql(ctx, "SELECT datname FROM pg_database WHERE NOT datistemplate")
	return strings.Fields(out), err
}

// Create makes name owned by the server's user, from from's template when
// from isn't "": refreshed first if older than MaxAge.
func (a admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	st := datastore.Store{Ref: name}
	if exists, err := a.pg.Exists(ctx, name); err != nil || exists {
		return st, err
	}
	tmpl := ""
	if from != "" {
		t, refreshed, err := a.pg.Snapshot(ctx, from, a.s.User, a.s.MaxAge)
		if err != nil {
			return st, err
		}
		if refreshed {
			a.s.Say(fmt.Sprintf("snapshotted database %s into %s", from, t))
		}
		tmpl = t
	}
	err := a.pg.Create(ctx, name, a.s.User, tmpl)
	st.Created = err == nil
	return st, err
}

func (a admin) Drop(ctx context.Context, name string) error { return a.pg.Drop(ctx, name) }
