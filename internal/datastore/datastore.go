// Package datastore is how displacer gives each worktree its own data on a
// data store the project already runs: a database on the base's Postgres,
// a bucket on its object store, a set of topics on its broker.
//
// The base runs the store's server once. A worktree overlay that forks a
// service using it gets its own store on that server, named by
// [Engine.OverlayName], as a copy of the base's or empty. The forked
// service's environment is rewritten to name it ([Engine.Rewrite]); the
// server's address never changes. The store is dropped when the worktree
// goes, and pruned if it went while the daemon wasn't looking
// ([Engine.Owns]).
//
// A store has a name and a ref. The name is displacer's: stable, made by
// OverlayName, what List, Owns, Drop and prune deal in. The ref is what a
// client writes to reach it, which [Admin.Create] returns: the same as the
// name for most engines, a database number on Redis, an access key on
// DynamoDB Local. The base's ref is its name.
//
// An engine is one kind of server. It says what it is ([Info]), how the
// compose file's environments name its store ([Engine.Defaults]), how a
// store appears in a client's settings, and makes an [Admin] for one
// running server. The Admin runs commands in the server's container
// ([Server.Exec]) or connects to its port ([Server.Dial]); it never needs
// a port published or credentials the container doesn't already have.
//
// Every engine passes the conformance suite in datastoretest against its
// real image. README.md says how to add one.
package datastore

import (
	"context"
	"errors"
	"io"
	"net"
	"time"
)

// Kind is what sort of store an engine keeps.
type Kind string

// Kinds of engine.
const (
	KindSQL      Kind = "sql"      // relational databases
	KindDocument Kind = "document" // document and wide-column stores
	KindKeyValue Kind = "keyvalue" // caches and key-value stores
	KindObject   Kind = "object"   // S3-style object stores
	KindStream   Kind = "stream"   // message brokers and streams
)

// Modes a worktree's store can start in.
const (
	// ModeCopy starts it as a copy of the base's.
	ModeCopy = "copy"
	// ModeFresh starts it empty; the app's migrations or seed fill it.
	// A broker's fresh store may hold the base's layout (its topics or
	// streams), never its messages.
	ModeFresh = "fresh"
	// ModeShared gives worktrees the base's store itself. Every engine
	// allows it, and it isn't listed in Info.Modes.
	ModeShared = "shared"
)

// Info is what an engine is. It never changes.
type Info struct {
	// Name is what x-displacer.database.engine says: "mysql".
	Name string
	// Title is how people write it: "MySQL".
	Title string
	Kind  Kind
	// Images are the image repositories the engine is inferred from when
	// the compose file names no engine, without registry or tag:
	// "mysql", "bitnami/mysql". "docker.io/library/mysql:8" matches "mysql".
	Images []string
	// Port is the port clients use when the service doesn't say: 5432.
	Port int
	// Unit is what one worktree gets, for people: "database", "bucket",
	// "topic prefix".
	Unit string
	// Modes are the modes the engine can start a worktree's store in,
	// ModeCopy and ModeFresh, the default first. ModeShared is always
	// allowed besides.
	Modes []string
	// Env are the variables that name the store in a client's environment.
	// In a worktree's forked services, each whose value is the base's ref
	// becomes the worktree's ref, and each that Rewrite recognizes is
	// rewritten. The compose file can add more.
	Env []string
}

// Can reports whether the engine starts stores in mode.
func (i Info) Can(mode string) bool {
	if mode == ModeShared {
		return true
	}
	for _, m := range i.Modes {
		if m == mode {
			return true
		}
	}
	return false
}

// Config is one server's store as the compose file sets it up.
type Config struct {
	// Name is the base's store: a database, a bucket, a topic prefix.
	Name     string
	User     string
	Password string
	// Options are x-displacer.database.options, for what only this engine
	// needs (a bootstrap address, a region). Package docs list them.
	Options map[string]string
}

// Env looks a variable up in a service's environment, "" when unset.
type Env func(key string) string

// Engine is one kind of data store server.
type Engine interface {
	Info() Info
	// Defaults is the Config the image would use, read from the server
	// service's environment, and from the environments of the services
	// that use it (clients returns the first value set among them) for
	// what only clients say, like an access key or a topic prefix. The
	// compose file's x-displacer.database overrides each field it sets.
	// A Config with no Name makes the compose file fail to load, asking
	// for name:.
	Defaults(server, clients Env) Config
	// OverlayName is instance's store beside base: unique per instance,
	// the same every time, and never the base.
	OverlayName(base, instance string) string
	// Owns reports whether OverlayName(base, i) could have made name for
	// some instance i. Prune drops what it owns and no worktree uses, so
	// when unsure it says false.
	Owns(base, name string) bool
	// Rewrite is value, a client's setting that names the store whose ref
	// is from, pointed at the store whose ref is to instead, and whether
	// it named from at all. A value equal to from is replaced before
	// Rewrite is asked; Rewrite is for URLs and other forms
	// ("mysql://u@db:3306/app").
	Rewrite(value, from, to string) (string, bool)
	// HostEnv is what the worktree's env file says about a store, for a
	// dev server or tests on the host reaching the server at
	// localhost:port: KEY=value lines such as DATABASE_URL=… or
	// AWS_ACCESS_KEY_ID=…. It may be empty. When two stores give one key,
	// the first wins.
	HostEnv(c Config, port int, ref string) []string
	// Admin administers one running server.
	Admin(s Server) Admin
}

// Store is a worktree's store as Create leaves it.
type Store struct {
	// Ref is what clients write to reach it (see the package doc).
	Ref string
	// Created is false when it already existed and Create changed nothing.
	Created bool
}

// Admin makes and drops stores on one server. Every method is safe to
// repeat, and callers serialize them per server. Server.Name is the base,
// which List and a fresh Create may use.
type Admin interface {
	// Wait returns once the server takes commands, or ctx ends. It never
	// returns nil for the throwaway server an image runs during first-run
	// setup. An error wrapping ErrUnsuitable says the server will never
	// do (run in memory, say), and why; callers stop waiting.
	Wait(ctx context.Context) error
	// List is every store on the server a worktree could have, the base's
	// included, by name: never the server's own system stores.
	List(ctx context.Context) ([]string, error)
	// Create makes store name, as a copy of from or fresh when from is "",
	// unless it exists, and returns its ref either way. A copy reads from
	// while its clients keep using it and never locks them out. An engine
	// whose store has no presence until something is written to it may
	// report Created each time.
	Create(ctx context.Context, name, from string) (Store, error)
	// Drop removes store name and everything in it, ending its clients'
	// sessions if the engine has them. Dropping a store that doesn't
	// exist is not an error.
	Drop(ctx context.Context, name string) error
}

// ErrUnsuitable marks a server that can't give worktrees stores as it is
// configured. The error it wraps says what to change.
var ErrUnsuitable = errors.New("this server can't give worktrees their own stores")

// Exec runs cmd in the server's container with env added and returns its
// trimmed stdout. A non-zero exit is an error carrying stderr. Output is
// capped, so move data with commands that keep it in the container.
type Exec func(ctx context.Context, cmd []string, env ...string) (string, error)

// Stream runs cmd like Exec, with stdin (when not nil) as its input and
// stdout copied to stdout as it runs.
type Stream func(ctx context.Context, cmd []string, env []string, stdin io.Reader, stdout io.Writer) error

// Dial connects to port in the server's container, wherever it runs.
type Dial func(ctx context.Context, port int) (net.Conn, error)

// Server is one running server, as an Admin reaches it.
type Server struct {
	Config
	// Port is the port clients use: the service's own that matches
	// Info.Port, else its first, else Info.Port.
	Port int
	// Env is the server service's environment as the compose file sets
	// it (MYSQL_ROOT_PASSWORD, MINIO_REGION). Always set.
	Env Env
	// Exec runs a command in the server's container. Always set.
	Exec Exec
	// Stream is Exec with streams. It may be nil: an Admin that needs it
	// fails without it.
	Stream Stream
	// Dial connects to the container's ports. Always set. Engines whose
	// image has no admin tool use it with a Go client.
	Dial Dial
	// MaxAge is how old a snapshot that copies are made from may be, for
	// engines that copy from one.
	MaxAge time.Duration
	// Note tells the person something the Admin did that they'd want to
	// know ("snapshotted app into app_template"). It may be nil.
	Note func(msg string)
}

// Say calls Note if it is set.
func (s Server) Say(msg string) {
	if s.Note != nil {
		s.Note(msg)
	}
}
