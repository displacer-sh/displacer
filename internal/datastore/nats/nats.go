// Package nats is the NATS JetStream engine. A worktree's store is a
// prefix: its own subjects, streams, key-value buckets and object stores
// beside the base's on the same server, in the one account a plain
// `nats -js` container has.
//
// Accounts would isolate a worktree without the app's help, but they need
// server configuration (an accounts block, or operator mode) that a plain
// container doesn't have, and a new account is a new connection identity
// for every client. JetStream domains are per server, not per client. So
// the unit is a prefix, the way a Kafka engine gives a worktree a topic
// prefix, and it isolates only an app that reads its prefix from the
// environment.
//
// # The contract
//
// The app reads its prefix from NATS_PREFIX (or NATS_SUBJECT_PREFIX), and
// the compose file names the base's prefix: x-displacer.database.name, or
// NATS_PREFIX in the server's own environment, which nats-server ignores.
// With prefix "app":
//
//   - every subject the app publishes or subscribes to starts with the
//     token "app": "app.orders.created", "app.orders.>".
//   - every stream's subjects are all under that token, and its name starts
//     with the prefix and an underscore, in either case: "APP_ORDERS".
//   - every key-value bucket and object store is named the same way:
//     "app_sessions", "app_files".
//
// A worktree "feat/x" gets the prefix "app--feat-x": subjects
// "app--feat-x.orders.created", the stream "APP--FEAT-X_ORDERS" and the
// bucket "app--feat-x_sessions". The instance is joined with hyphens, not
// underscores, so that a name's first underscore after the prefix ends it:
// no worktree's names can be read as another's.
//
// In a forked service, the variables in [Engine.Info]'s Env, and any the
// compose file adds, are rewritten. A value equal to the prefix becomes the
// worktree's; a subject whose first token is the prefix gets the
// worktree's ("app.orders.created" becomes "app--feat-x.orders.created");
// a stream or bucket name that starts with the prefix and an underscore
// gets the worktree's in the same case ("APP_ORDERS" becomes
// "APP--FEAT-X_ORDERS"). Anything else is left alone.
//
// # Stores on the server
//
// A stream belongs to a prefix when all its subjects are under the
// prefix's token. A key-value bucket's or object store's stream (KV_*,
// OBJ_*) belongs to it by the bucket's name. A worktree's store exists once
// displacer has made it: Create records it as a key in the key-value bucket
// "displacer-stores", and Drop deletes it there. List is those keys and the
// first subject tokens of the server's streams, which is how the base's
// prefix is found.
//
// # Copies
//
// A copy creates each of the base's streams again with its config
// re-subjected and renamed, then fills it server-side: the new stream
// sources the base's with a subject transform per subject (NATS 2.10 or
// later) until it has read the base's last message as of the start, and
// the source is then removed. The base's clients are never paused; the
// source reads it with its own consumer. The copy is the base's log up to
// a moment: messages are restamped (a MaxAge starts over), sequence
// numbers and key-value revisions are new, and an object's metadata still
// names the base's bucket, which clients don't read.
//
// What is not copied: consumers (the app makes its own, and the base's
// positions would mean nothing in the new sequence), the messages of work
// queue and interest streams (reading those would take them from the
// base's consumers), and the messages of streams that mirror or source
// others (they fill again from the worktree's copies of their origins).
// Those streams are created empty, with a note.
//
// # Fresh
//
// A fresh store is the base's layout without its messages: each of the
// base's streams, key-value buckets and object stores created again,
// re-subjected and renamed as for a copy, and empty. Consumers are left
// for the app to make. A base with nothing on it yet gives a fresh store
// nothing, and the app creates its own.
package nats

import (
	"net/url"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// Engine is NATS JetStream.
type Engine struct{}

const (
	// sep joins the base's prefix and an instance. It isn't the underscore
	// that ends a prefix in a stream's or bucket's name.
	sep = "-"
	// maxName keeps a prefix short enough that the stream names made from
	// it stay well inside what a file name can hold.
	maxName = 64
	// port is the client port of the nats image.
	port = 4222
	// envPrefix and envSubjectPrefix are the variables an app reads its
	// prefix from.
	envPrefix, envSubjectPrefix = "NATS_PREFIX", "NATS_SUBJECT_PREFIX"
)

// Info implements datastore.Engine.
func (Engine) Info() datastore.Info {
	return datastore.Info{
		Name: "nats", Title: "NATS JetStream", Kind: datastore.KindStream,
		Images: []string{"nats", "bitnami/nats"},
		Port:   port,
		Unit:   "subject prefix",
		Modes:  []string{datastore.ModeCopy, datastore.ModeFresh},
		Env:    []string{envPrefix, envSubjectPrefix},
	}
}

// Defaults is the prefix in the clients' NATS_PREFIX or NATS_SUBJECT_PREFIX,
// else the server's: the image itself names none, so the compose file sets
// one of them, or x-displacer.database.name.
func (Engine) Defaults(server, clients datastore.Env) datastore.Config {
	for _, env := range []datastore.Env{clients, server} {
		for _, k := range []string{envPrefix, envSubjectPrefix} {
			if v := env(k); v != "" {
				return datastore.Config{Name: v}
			}
		}
	}
	return datastore.Config{}
}

// OverlayName is "<base>--<instance>", the instance in lowercase letters,
// digits and hyphens, cut to 64 bytes with a hash.
func (Engine) OverlayName(base, instance string) string {
	return datastore.Joined(base, instance, sep, maxName)
}

// Owns reports whether name is a worktree's prefix beside base.
func (Engine) Owns(base, name string) bool {
	return datastore.OwnsJoined(base, name, sep, maxName)
}

// Rewrite points a subject under from, or a stream or bucket name that
// starts with from and an underscore, at to.
func (Engine) Rewrite(value, from, to string) (string, bool) {
	if from == "" {
		return value, false
	}
	if s, ok := mapSubject(value, from, to); ok {
		return s, true
	}
	for _, kind := range []string{kvPrefix, objPrefix, ""} {
		if rest, ok := strings.CutPrefix(value, kind); ok && under(rest, from) {
			return kind + rename(rest, from, to), true
		}
	}
	return value, false
}

// HostEnv is the server's nats:// URL on localhost and the worktree's
// prefix.
func (Engine) HostEnv(c datastore.Config, port int, ref string) []string {
	u := url.URL{Scheme: "nats", Host: "localhost:" + strconv.Itoa(port)}
	switch {
	case c.User != "" && c.Password != "":
		u.User = url.UserPassword(c.User, c.Password)
	case c.User != "":
		u.User = url.User(c.User)
	}
	return []string{"NATS_URL=" + u.String(), envPrefix + "=" + ref}
}

// Admin connects to the server's client port with the NATS Go client.
func (Engine) Admin(s datastore.Server) datastore.Admin { return admin{s: s} }
