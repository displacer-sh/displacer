// Package mongo is the MongoDB engine: a database per worktree on the base's
// server, made and copied by running mongosh, mongodump and mongorestore in
// the server's container.
package mongo

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/datastore"
)

// Engine is MongoDB.
type Engine struct{}

// DefaultName is the base's database when neither the compose file nor the
// image's environment names one. MONGO_INITDB_DATABASE is only where the
// image runs its init scripts, and most apps put the database in their URL,
// which the compose file's x-displacer.database.name then names. When
// nothing does, "test" is what a client without a database uses: the shell,
// the drivers and Mongoose all fall back to it.
const DefaultName = "test"

// maxName is the longest database name the engine makes. MongoDB allows 63
// bytes on Linux (and 38 on Atlas).
const maxName = 63

// marker is the empty collection that makes a new database exist: MongoDB
// lists a database only once it holds a collection.
const marker = "_displacer"

// system are the databases the server keeps for itself.
var system = []string{"admin", "config", "local"}

// Info implements datastore.Engine.
func (Engine) Info() datastore.Info {
	return datastore.Info{
		Name: "mongo", Title: "MongoDB", Kind: datastore.KindDocument,
		Images: []string{"mongo", "bitnami/mongodb", "bitnamilegacy/mongodb", "mongodb/mongodb-community-server"},
		Port:   27017, Unit: "database",
		Modes: []string{datastore.ModeCopy, datastore.ModeFresh},
		Env: []string{"MONGO_URL", "MONGODB_URI", "MONGO_URI", "DATABASE_URL",
			"MONGO_DATABASE", "MONGODB_DATABASE", "DB_NAME"},
	}
}

// Defaults reads the root user and password of the mongo image
// (MONGO_INITDB_ROOT_*), of mongodb-community-server (MONGODB_INITDB_ROOT_*)
// and of bitnami (MONGODB_ROOT_USER, which is "root" when its password is
// set). The database is MONGO_INITDB_DATABASE, MONGODB_INITDB_DATABASE or
// bitnami's MONGODB_DATABASE. When the server names none, the clients'
// MONGO_DATABASE, MONGODB_DATABASE or DB_NAME does, else [DefaultName].
func (Engine) Defaults(server, clients datastore.Env) datastore.Config {
	env := server
	first := func(keys ...string) string {
		for _, k := range keys {
			if v := env(k); v != "" {
				return v
			}
		}
		return ""
	}
	c := datastore.Config{
		User:     first("MONGO_INITDB_ROOT_USERNAME", "MONGODB_INITDB_ROOT_USERNAME", "MONGODB_ROOT_USER"),
		Password: first("MONGO_INITDB_ROOT_PASSWORD", "MONGODB_INITDB_ROOT_PASSWORD", "MONGODB_ROOT_PASSWORD"),
		Name:     first("MONGO_INITDB_DATABASE", "MONGODB_INITDB_DATABASE", "MONGODB_DATABASE"),
	}
	if c.User == "" && server("MONGODB_ROOT_PASSWORD") != "" {
		c.User = "root"
	}
	if c.Name == "" {
		env = clients
		c.Name = first("MONGO_DATABASE", "MONGODB_DATABASE", "DB_NAME")
	}
	if c.Name == "" {
		c.Name = DefaultName
	}
	return c
}

// OverlayName is "<base>__<instance>", cut to 63 bytes with a hash.
func (Engine) OverlayName(base, instance string) string {
	return datastore.Joined(base, instance, "_", maxName)
}

// Owns reports whether name is a worktree's database of base.
func (Engine) Owns(base, name string) bool {
	return !slices.Contains(system, name) && datastore.OwnsJoined(base, name, "_", maxName)
}

// Rewrite points a mongodb:// or mongodb+srv:// URL's database at to. The
// URL is edited in place, so hosts, credentials and options such as
// ?authSource=admin come out as they went in. A URL with no database names
// [DefaultName], so it is rewritten only when from is that.
func (Engine) Rewrite(value, from, to string) (string, bool) {
	scheme, rest, ok := strings.Cut(value, "://")
	if !ok || (!strings.EqualFold(scheme, "mongodb") && !strings.EqualFold(scheme, "mongodb+srv")) {
		return value, false
	}
	// A password with "/" or "?" is percent-encoded, so the first of
	// either ends the authority.
	hosts, tail := rest, ""
	if i := strings.IndexAny(rest, "/?"); i >= 0 {
		hosts, tail = rest[:i], rest[i:]
	}
	path, query := tail, ""
	if i := strings.Index(tail, "?"); i >= 0 {
		path, query = tail[:i], tail[i:]
	}
	db := strings.TrimPrefix(path, "/")
	if (db == "" && from != DefaultName) || (db != "" && db != from) {
		return value, false
	}
	return scheme + "://" + hosts + "/" + to + query, true
}

// HostEnv is MONGODB_URI, a mongodb:// URL for the root user, whose account
// lives in admin.
func (Engine) HostEnv(c datastore.Config, port int, ref string) []string {
	u := datastore.LocalURL("mongodb", c, port, ref)
	if c.User != "" {
		u += "?authSource=admin"
	}
	return []string{"MONGODB_URI=" + u}
}

// Admin runs mongosh (or mongo, on old images) in the server's container.
func (Engine) Admin(s datastore.Server) datastore.Admin { return admin{s: s} }

type admin struct{ s datastore.Server }

// shell finds the client and gives it the root login. The script and the
// login arrive in the environment, never in the command line.
const shell = `c=mongosh; command -v mongosh >/dev/null 2>&1 || c=mongo
if [ -n "$DX_USER" ]; then set -- -u "$DX_USER" -p "$DX_PASS" --authenticationDatabase admin; else set --; fi
exec "$c" --quiet "$@" --eval "$DX_JS"`

// copyScript dumps $DX_FROM to a file and restores it as $DX_TO, so a
// failed dump stops the script instead of restoring nothing.
const copyScript = `set -e
if [ -n "$DX_USER" ]; then set -- -u "$DX_USER" -p "$DX_PASS" --authenticationDatabase admin; else set --; fi
f=$(mktemp)
trap 'rm -f "$f"' EXIT
mongodump --quiet "$@" --db="$DX_FROM" --archive="$f"
mongorestore --quiet "$@" --archive="$f" --nsFrom="$DX_FROM.*" --nsTo="$DX_TO.*"`

func (a admin) env(extra ...string) []string {
	return append([]string{"DX_USER=" + a.s.User, "DX_PASS=" + a.s.Password}, extra...)
}

// eval runs JavaScript in the shell and returns what it printed.
func (a admin) eval(ctx context.Context, js string) (string, error) {
	return a.s.Exec(ctx, []string{"sh", "-c", shell}, a.env("DX_JS="+js)...)
}

// Wait returns once the final server answers. The image starts a throwaway
// mongod on localhost to make its root user, then restarts it, and the
// shell may reach either: so a server counts only when its command line is
// not the throwaway one's (which has --fork).
func (a admin) Wait(ctx context.Context) error {
	const js = `print(db.adminCommand({getCmdLineOpts: 1}).argv.join(" "))`
	last := fmt.Errorf("the server is still starting")
	for {
		out, err := a.eval(ctx, js)
		if err == nil && !strings.Contains(" "+out+" ", " --fork ") {
			return nil
		}
		if err != nil {
			last = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for mongod: %w", last)
		case <-time.After(time.Second):
		}
	}
}

// List is every database but the server's own.
func (a admin) List(ctx context.Context) ([]string, error) {
	out, err := a.eval(ctx, `db.adminCommand({listDatabases: 1, nameOnly: true}).databases.forEach(function (d) { print(d.name) })`)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, n := range strings.Fields(out) {
		if !slices.Contains(system, n) {
			names = append(names, n)
		}
	}
	return names, nil
}

// Create makes database name, restored from a dump of from when it isn't "".
// Either way it ends holding a collection, so it exists and shows in List
// even when the base is empty.
func (a admin) Create(ctx context.Context, name, from string) (datastore.Store, error) {
	have, err := a.List(ctx)
	if err != nil {
		return datastore.Store{}, err
	}
	if slices.Contains(have, name) {
		return datastore.Store{Ref: name}, nil
	}
	if slices.Contains(system, name) {
		return datastore.Store{}, fmt.Errorf("%q is one of the server's own databases", name)
	}
	if from != "" {
		_, err := a.s.Exec(ctx, []string{"sh", "-c", copyScript}, a.env("DX_FROM="+from, "DX_TO="+name)...)
		if err != nil {
			_ = a.Drop(ctx, name)
			return datastore.Store{}, fmt.Errorf("copying database %s to %s: %w", from, name, err)
		}
	}
	if _, err := a.eval(ctx, createJS(name)); err != nil {
		return datastore.Store{}, err
	}
	return datastore.Store{Ref: name, Created: true}, nil
}

// Drop removes database name.
func (a admin) Drop(ctx context.Context, name string) error {
	if slices.Contains(system, name) {
		return fmt.Errorf("%q is one of the server's own databases", name)
	}
	_, err := a.eval(ctx, `db.getSiblingDB(`+quote(name)+`).dropDatabase()`)
	return err
}

// createJS adds the marker collection unless the database has a collection.
func createJS(name string) string {
	return `var d = db.getSiblingDB(` + quote(name) + `);` +
		`if (d.getCollectionNames().length == 0) { d.createCollection("` + marker + `") }`
}

// quote is s as a JavaScript string.
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
