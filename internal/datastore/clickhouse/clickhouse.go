// Package clickhouse is the ClickHouse engine: a database per worktree on
// the base's server, made and dropped by clickhouse-client run in the
// server's container.
//
// # Copying
//
// ClickHouse has no snapshot of a whole database that a reader can take
// without configuration: BACKUP needs a backup disk or an allowed path in
// the server's config, which the stock images don't have. So a copy is made
// the way ClickHouse itself offers, table by table, with no lock on the
// base's writers:
//
//   - for each table of a MergeTree, Log or Memory engine,
//     CREATE TABLE new.t AS old.t (same columns, engine and settings) and
//     INSERT INTO new.t SELECT * FROM old.t. Each INSERT reads the parts the
//     table has when it starts, so a table is consistent in itself, but two
//     tables are read at slightly different moments.
//   - views and materialized views are made last, from their stored
//     definitions with the database's name rewritten (names in string
//     literals are left alone; an alias named like the database would be
//     rewritten too, and fail the copy rather than copy wrongly). A
//     materialized view that stores into a TO table gets that table's data
//     with the other tables. One with its own inner table is copied empty:
//     it fills as the worktree writes.
//
// What a copy leaves out, with a note to the person: dictionaries, live and
// window views, and tables of other engines (Replicated*, Distributed,
// Merge, Buffer, Kafka, S3, external databases). Copying those would share
// state with the base or consume from the same source twice. A copy that
// fails part way is dropped, so Create can be repeated.
//
// # Options
//
// None.
//
// # Stores
//
// The unit is a database. "default" is a real store apps use, so it is the
// base when CLICKHOUSE_DB is unset, and List offers it only then. The
// system databases (system, INFORMATION_SCHEMA, information_schema) are
// never listed, owned, created or dropped.
package clickhouse

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// MaxName is the longest database name the engine makes: well under the
// filesystem's limit, short enough for a table path.
const MaxName = 63

// Engine is ClickHouse.
type Engine struct{}

// Info implements datastore.Engine.
func (Engine) Info() datastore.Info {
	return datastore.Info{
		Name: "clickhouse", Title: "ClickHouse", Kind: datastore.KindSQL,
		Images: []string{"clickhouse/clickhouse-server", "clickhouse", "bitnami/clickhouse"},
		// 8123, the HTTP interface: what most clients use by default
		// (clickhouse-connect, the JS client, JDBC, BI tools). The native
		// port 9000 is the Go and C++ drivers'; HostEnv follows whichever
		// port the service publishes.
		Port: 8123, Unit: "database",
		Modes: []string{datastore.ModeCopy, datastore.ModeFresh},
		Env:   []string{"CLICKHOUSE_DB", "CLICKHOUSE_DATABASE", "CLICKHOUSE_URL", "DATABASE_URL"},
	}
}

// Defaults reads what the clickhouse image does: CLICKHOUSE_DB (else
// "default"), CLICKHOUSE_USER (else "default") and CLICKHOUSE_PASSWORD. The
// Bitnami image's CLICKHOUSE_ADMIN_USER and CLICKHOUSE_ADMIN_PASSWORD are
// read when the others are unset.
func (Engine) Defaults(env, _ datastore.Env) datastore.Config {
	first := func(keys ...string) string {
		for _, k := range keys {
			if v := env(k); v != "" {
				return v
			}
		}
		return ""
	}
	c := datastore.Config{
		Name:     env("CLICKHOUSE_DB"),
		User:     first("CLICKHOUSE_USER", "CLICKHOUSE_ADMIN_USER"),
		Password: first("CLICKHOUSE_PASSWORD", "CLICKHOUSE_ADMIN_PASSWORD"),
	}
	if c.Name == "" {
		c.Name = "default"
	}
	if c.User == "" {
		c.User = "default"
	}
	return c
}

// OverlayName is "<base>__<instance>", cut to 63 bytes with a hash.
func (Engine) OverlayName(base, instance string) string {
	return datastore.Joined(base, instance, "_", MaxName)
}

// Owns reports whether name is a worktree's database of base: never a
// system database, "default" or a database a move kept aside.
func (Engine) Owns(base, name string) bool {
	return !system(name) && datastore.OwnsJoined(base, name, "_", MaxName)
}

// Rewrite points a clickhouse:// or tcp:// URL's path at to, and an
// http(s) URL on ClickHouse's own HTTP ports (8123, 8443) whose database
// parameter is from.
func (Engine) Rewrite(value, from, to string) (string, bool) {
	if v, ok := datastore.RewriteURLPath(value, []string{"clickhouse", "clickhouses", "tcp"}, from, to); ok {
		return v, true
	}
	return rewriteHTTP(value, from, to)
}

// HostEnv is CLICKHOUSE_URL: an http:// URL with the database as a query
// parameter for the HTTP ports, a clickhouse:// URL with it as the path for
// the native ports (9000, 9440).
func (Engine) HostEnv(c datastore.Config, port int, ref string) []string {
	switch port {
	case 9000, 9440:
		return []string{"CLICKHOUSE_URL=" + datastore.LocalURL("clickhouse", c, port, ref)}
	}
	scheme := "http"
	if port == 8443 {
		scheme = "https"
	}
	u := url.URL{Scheme: scheme, Host: net.JoinHostPort("localhost", strconv.Itoa(port)), Path: "/",
		RawQuery: "database=" + url.QueryEscape(ref)}
	if c.User != "" {
		u.User = url.UserPassword(c.User, c.Password)
		if c.Password == "" {
			u.User = url.User(c.User)
		}
	}
	return []string{"CLICKHOUSE_URL=" + u.String()}
}

// system reports whether name is one of the server's own databases.
func system(name string) bool {
	switch strings.ToLower(name) {
	case "system", "information_schema":
		return true
	}
	return false
}
