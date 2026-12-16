// Package rabbitmq is the RabbitMQ engine (rabbitmq, bitnami/rabbitmq). A
// worktree gets its own virtual host on the base's node.
//
// # Virtual hosts
//
// A vhost isolates its exchanges, queues, bindings, policies and
// permissions from every other, and an AMQP URL names it as its path:
// amqp://user:pass@rabbit:5672/app. So unlike a broker with a topic
// prefix, a worktree is isolated without the app's help: its URL is
// rewritten and nothing else changes. The default vhost "/" is written
// "%2F" in a URL, or the path is left out; both are read as "/".
//
// The base's vhost is RABBITMQ_DEFAULT_VHOST (bitnami: RABBITMQ_VHOST),
// else "/". Its user and password are RABBITMQ_DEFAULT_USER and
// RABBITMQ_DEFAULT_PASS (bitnami: RABBITMQ_USERNAME and RABBITMQ_PASSWORD),
// else guest and guest. bitnami's own default user is "user" with password
// "bitnami": a compose file that relies on it says user: and password:
// under x-displacer.database for the env file's URL to work.
//
// A worktree "feat/x" of the vhost "app" gets "app__feat_x". The default
// vhost's worktrees are named as if it were called "root": "root__feat_x",
// since "/__feat_x" would be written "%2F__feat_x" in every URL. A server
// whose base is "/" therefore also owns "root__…" vhosts: don't name a
// vhost of your own that way.
//
// # Fresh
//
// A worktree's vhost starts fresh: the base's layout without its messages.
// Its exchanges, queues (of the same type: a quorum queue stays quorum, a
// stream stays a stream), bindings and policies are made again in the
// new vhost, with the base vhost's default queue type, and each user with permissions (and topic permissions) on the base's
// vhost gets the same on the worktree's. The server's user gets full
// permissions if it had none there. Runtime parameters are not carried:
// a shovel or federation link in the worktree's vhost would consume from
// the same places as the base's and take its messages.
//
// rabbitmqctl export_definitions has no per-vhost form (only the
// management plugin's HTTP API has one, and not every image enables it),
// so the Admin exports the node's definitions, keeps the base vhost's in
// Go, points them at the new vhost, and imports them with
// import_definitions. Nothing in the base is paused or read from its
// queues.
//
// Messages are never copied, so copy is not a mode. Moving them takes the
// shovel plugin, which isn't enabled by default, and a shovel consumes the
// queue it reads: copying would take the base's messages from its
// consumers, unless every queue were first fed through a temporary fanout,
// which changes the base's layout under its app.
//
// The Admin runs rabbitmqctl and rabbitmq-diagnostics in the node's
// container. A vhost is tagged "displacer" once it is complete, so a
// Create interrupted half way is finished by the next.
package rabbitmq

import (
	"net/url"
	"slices"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

// Engine is RabbitMQ.
type Engine struct{}

const (
	// port is AMQP's.
	port = 5672
	// sep joins a vhost and an instance, doubled.
	sep = "_"
	// maxName is the longest vhost AMQP's connection.open can name: a
	// short string.
	maxName = 255
	// defaultVhost is the vhost every node has.
	defaultVhost = "/"
	// rootStem stands for the default vhost in its worktrees' names.
	rootStem = "root"
)

var schemes = []string{"amqp", "amqps"}

// Info implements datastore.Engine.
func (Engine) Info() datastore.Info {
	return datastore.Info{
		Name: "rabbitmq", Title: "RabbitMQ", Kind: datastore.KindStream,
		Images: []string{"rabbitmq", "bitnami/rabbitmq", "bitnamilegacy/rabbitmq"},
		Port:   port, Unit: "virtual host",
		Modes: []string{datastore.ModeFresh},
		Env: []string{"AMQP_URL", "RABBITMQ_URL", "CLOUDAMQP_URL", "BROKER_URL", "CELERY_BROKER_URL",
			"RABBITMQ_VHOST", "AMQP_VHOST"},
	}
}

// Defaults reads what the rabbitmq and bitnami images do: the default
// vhost, user and password, else "/", guest and guest.
func (Engine) Defaults(env, _ datastore.Env) datastore.Config {
	first := func(def string, keys ...string) string {
		for _, k := range keys {
			if v := env(k); v != "" {
				return v
			}
		}
		return def
	}
	return datastore.Config{
		Name:     first(defaultVhost, "RABBITMQ_DEFAULT_VHOST", "RABBITMQ_VHOST"),
		User:     first("guest", "RABBITMQ_DEFAULT_USER", "RABBITMQ_USERNAME"),
		Password: first("guest", "RABBITMQ_DEFAULT_PASS", "RABBITMQ_PASSWORD"),
	}
}

// stem is what a base's worktrees' names start with: the base, or "root"
// for the default vhost.
func stem(base string) string {
	if base == defaultVhost {
		return rootStem
	}
	return base
}

// OverlayName is "<base>__<instance>", or "root__<instance>" for the
// default vhost, cut to 255 bytes with a hash.
func (Engine) OverlayName(base, instance string) string {
	return datastore.Joined(stem(base), instance, sep, maxName)
}

// Owns reports whether name is a worktree's vhost of base.
func (Engine) Owns(base, name string) bool {
	return datastore.OwnsJoined(stem(base), name, sep, maxName)
}

// Rewrite points an amqp:// or amqps:// URL whose vhost is from at to.
func (Engine) Rewrite(value, from, to string) (string, bool) {
	u, err := url.Parse(value)
	if err != nil || u.Opaque != "" || !slices.Contains(schemes, strings.ToLower(u.Scheme)) {
		return value, false
	}
	if vhost(u) != from {
		return value, false
	}
	setVhost(u, to)
	return u.String(), true
}

// vhost is the vhost u names: its decoded path, or "/" when it has none.
func vhost(u *url.URL) string {
	if v := strings.TrimPrefix(u.Path, "/"); v != "" {
		return v
	}
	return defaultVhost
}

// setVhost makes u's path name v, escaped so "/" is "%2F".
func setVhost(u *url.URL, v string) {
	u.Path = "/" + v
	u.RawPath = "/" + url.PathEscape(v)
}

// HostEnv is AMQP_URL, an amqp:// URL on localhost naming the vhost.
func (Engine) HostEnv(c datastore.Config, port int, ref string) []string {
	u := &url.URL{Scheme: "amqp", Host: "localhost:" + strconv.Itoa(port)}
	switch {
	case c.User != "" && c.Password != "":
		u.User = url.UserPassword(c.User, c.Password)
	case c.User != "":
		u.User = url.User(c.User)
	}
	setVhost(u, ref)
	return []string{"AMQP_URL=" + u.String()}
}

// Admin runs rabbitmqctl in the node's container.
func (Engine) Admin(s datastore.Server) datastore.Admin { return admin{s: s} }
