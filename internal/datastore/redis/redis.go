// Package redis is the engines for servers that speak the Redis protocol:
// Redis, Valkey and KeyDB. A worktree gets one numbered logical database
// ("SELECT n") on the base's server.
//
// A store's name is displacer's ("0__feat_x": the base's number, then the
// instance); its ref is the database number clients write ("7"). The base's
// store is the number its clients use: 0, or what REDIS_DB says. Create
// picks a free database (empty and unclaimed), preferring the same number
// for the same name, and claims it with a marker key, [Marker], that holds
// the name. List, Drop and Create find a store by its marker, so a database
// an application or a person put data in is never touched. A server with
// no free database refuses the Create: raise its databases setting.
//
// Stores start fresh by default. All three can also copy: the base's keys
// are walked with SCAN and copied with COPY (Redis 6.2 and later, Valkey,
// KeyDB 6.3), a page at a time in short Lua scripts, so the base's clients
// are never locked out. A copy taken while the base's clients write is not
// a snapshot: keys written or deleted during it may or may not be in it.
// While it runs the database's marker is "pending:<name>" ([Pending]), and
// it becomes the name only once the copy is done. List gives a pending
// store by its name, so prune drops one whose worktree has gone, and Drop
// removes it. A Create that
// finds its own name pending empties that database and copies again.
//
// Known limit: the marker is a key in the worktree's database, so a
// worktree that runs FLUSHDB (or FLUSHALL, which empties every database)
// deletes it. The database then looks free and drops out of List. The next
// Create claims a database again and may pick a different number (the same
// one when it is still free, which a hash of the name makes likely), while
// the forked service keeps pointing at the old number until it is
// recreated with the new ref.
//
// The engine reads no options.
package redis

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// Marker is the key in a claimed database that holds the store's name.
const Marker = "displacer:store"

// maxName is the longest store name.
const maxName = 64

// port is the protocol's port.
const port = 6379

// flavor is what differs between servers that speak the protocol.
type flavor struct {
	name, title string
	images      []string
	// cli are the admin tools to try, best first. Valkey's
	// image ships redis-cli too; KeyDB's only keydb-cli.
	cli []string
	// env are the extra variables that name the store.
	env []string
	// urlEnv is the flavor's own URL variable in HostEnv, besides REDIS_URL.
	urlEnv string
	// passwordEnv are the image's own password variables.
	passwordEnv []string
}

// Engine is one Redis-protocol server. Make one with [Redis], [Valkey]
// or [KeyDB].
type Engine struct{ f flavor }

var schemes = []string{"redis", "rediss", "valkey", "valkeys", "keydb"}

var commonEnv = []string{"REDIS_URL", "CACHE_URL", "REDIS_TLS_URL", "REDIS_DSN", "REDIS_CONNECTION_STRING",
	"BROKER_URL", "CELERY_BROKER_URL", "CELERY_RESULT_BACKEND", "SESSION_REDIS_URL",
	"REDIS_DB", "REDIS_DATABASE"}

// Redis is Redis, and Redis Stack's server.
func Redis() Engine {
	return Engine{flavor{name: "redis", title: "Redis",
		images:      []string{"redis", "bitnami/redis", "redis/redis-stack-server", "redis/redis-stack"},
		cli:         []string{"redis-cli", "valkey-cli"},
		passwordEnv: []string{"REDIS_PASSWORD"}}}
}

// Valkey is Valkey. Its image's valkey-cli and redis-cli are the same tool.
func Valkey() Engine {
	return Engine{flavor{name: "valkey", title: "Valkey",
		images: []string{"valkey/valkey", "bitnami/valkey"},
		cli:    []string{"valkey-cli", "redis-cli"},
		env:    []string{"VALKEY_URL"}, urlEnv: "VALKEY_URL",
		passwordEnv: []string{"VALKEY_PASSWORD", "REDIS_PASSWORD"}}}
}

// KeyDB is KeyDB.
func KeyDB() Engine {
	return Engine{flavor{name: "keydb", title: "KeyDB",
		images: []string{"eqalpha/keydb"},
		cli:    []string{"keydb-cli", "redis-cli"},
		env:    []string{"KEYDB_URL"}, urlEnv: "KEYDB_URL",
		passwordEnv: []string{"KEYDB_PASSWORD", "REDIS_PASSWORD"}}}
}

// Info implements datastore.Engine. Fresh is the default: a cache is best
// fresh, and a copied queue would run its jobs twice.
func (e Engine) Info() datastore.Info {
	return datastore.Info{
		Name: e.f.name, Title: e.f.title, Kind: datastore.KindKeyValue,
		Images: e.f.images, Port: port, Unit: "database number", Modes: []string{datastore.ModeFresh, datastore.ModeCopy},
		Env: append(slices.Clone(commonEnv), e.f.env...),
	}
}

// Defaults reads the image's password variable, or REDIS_PASSWORD in a
// client's environment. The server's own --requirepass is not in the
// environment: put it as password in x-displacer.database. The store is
// "0", or the number REDIS_DB says.
func (e Engine) Defaults(server, clients datastore.Env) datastore.Config {
	c := datastore.Config{Name: "0"}
	for _, env := range []datastore.Env{server, clients} {
		if v := env("REDIS_DB"); isNumber(v) {
			c.Name = v
			break
		}
	}
	for _, v := range []string{first(server, e.f.passwordEnv), clients("REDIS_PASSWORD")} {
		if v != "" {
			c.Password = v
			break
		}
	}
	return c
}

// first is the first of keys set in env.
func first(env datastore.Env, keys []string) string {
	for _, k := range keys {
		if v := env(k); v != "" {
			return v
		}
	}
	return ""
}

// isNumber reports whether s is a database number as written: "0", "12".
func isNumber(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0 && strconv.Itoa(n) == s
}

// OverlayName is "<base>__<instance>": "0__feat_x".
func (Engine) OverlayName(base, instance string) string {
	return datastore.Joined(base, instance, "_", maxName)
}

// Owns reports whether name is a worktree's store beside base.
func (Engine) Owns(base, name string) bool { return datastore.OwnsJoined(base, name, "_", maxName) }

// Rewrite points a redis://, rediss:// or valkey:// URL at database to:
// its path (none means 0) or its db= parameter, when that is from.
func (Engine) Rewrite(value, from, to string) (string, bool) {
	u, err := url.Parse(value)
	if err != nil || !isNumber(from) || !isNumber(to) || !slices.Contains(schemes, strings.ToLower(u.Scheme)) {
		return value, false
	}
	if db, has := u.Query()["db"]; has {
		if len(db) != 1 || db[0] != from {
			return value, false
		}
		q := u.Query()
		q.Set("db", to)
		u.RawQuery = q.Encode()
		return u.String(), true
	}
	cur := strings.Trim(u.Path, "/")
	if cur == "" {
		cur = "0"
	}
	if cur != from {
		return value, false
	}
	u.Path, u.RawPath = "/"+to, ""
	return u.String(), true
}

// HostEnv is REDIS_URL, and VALKEY_URL or KEYDB_URL for those flavors: a
// redis:// URL for database ref on localhost.
func (e Engine) HostEnv(c datastore.Config, port int, ref string) []string {
	u := url.URL{Scheme: "redis", Host: "localhost:" + strconv.Itoa(port), Path: "/" + ref}
	if c.Password != "" {
		u.User = url.UserPassword(c.User, c.Password)
	} else if c.User != "" {
		u.User = url.User(c.User)
	}
	out := []string{"REDIS_URL=" + u.String()}
	if e.f.urlEnv != "" {
		out = append(out, e.f.urlEnv+"="+u.String())
	}
	return out
}
