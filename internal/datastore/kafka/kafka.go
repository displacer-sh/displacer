// Package kafka is the engines for Kafka-protocol brokers: Kafka itself
// (apache/kafka, bitnami/kafka, confluentinc/cp-kafka) and Redpanda. A
// worktree gets a topic prefix on the base's broker.
//
// # Topic names
//
// A store is a topic prefix. The base's prefix is a name like "app", and
// its topics are the prefix, a dot, and the rest: "app.orders",
// "app.events". A worktree's prefix is the base's, two hyphens and the
// instance: "app--feat-x", whose topics are "app--feat-x.orders" and so on.
// Hyphens keep the worktree's part clear of the dot that ends a prefix and
// of the underscore Kafka warns against mixing with dots. A prefix is cut
// to 100 bytes with a hash, leaving the rest of Kafka's 249 for the topic.
//
// This isolates a worktree only if its services name their topics from
// the environment. In the variables that name the store (Info.Env, plus
// any the compose file adds under x-displacer.database.env):
//
//   - a value equal to the base's prefix is a prefix, and becomes the
//     worktree's: TOPIC_PREFIX=app or KAFKA_TOPIC_PREFIX=app;
//   - a value that starts with the prefix and a dot is a full topic name,
//     and gets the worktree's prefix instead: KAFKA_TOPIC=app.orders;
//   - a comma-separated list of topic names is rewritten name by name:
//     KAFKA_TOPICS=app.orders,app.events. Names without the prefix stay.
//
// Anything else is left alone. Broker addresses (KAFKA_BROKERS,
// KAFKA_BOOTSTRAP_SERVERS) never change: displacer keeps the broker where
// it was. Topic patterns ("app\..*") aren't rewritten.
//
// The base's prefix is x-displacer.database.name, or else TOPIC_PREFIX
// from the services that use the broker, or else the broker service's.
// No image reads a prefix, and apache/kafka and cp-kafka turn every
// KAFKA_* variable into broker config, so the default isn't
// KAFKA_TOPIC_PREFIX. A worktree's env file gets TOPIC_PREFIX=<prefix>.
//
// # Stores
//
// A prefix exists while a topic has it. A fresh store is every topic the
// base has, under the worktree's prefix, with the same partitions,
// replication factor and topic config and no messages, so that consumers
// work without auto-creating topics. Messages are not copied: a copy
// through the console tools loses keys, headers, timestamps and binary
// values, and offsets and consumer groups can't follow, so the modes are
// fresh and shared. A base with no topics yet gives a prefix with none, so
// Create reports it created every time until the base has topics.
//
// The Admin runs the image's own tools in the broker's container: rpk on
// Redpanda, kafka-topics on Kafka, against localhost:9092. A broker whose
// plaintext listener is elsewhere, or that needs SASL, isn't supported.
package kafka

import (
	"slices"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/datastore"
)

const (
	// sep joins a base prefix and an instance, doubled: "app--feat-x".
	sep = "-"
	// dot ends a prefix in a topic name: "app.orders".
	dot = "."
	// maxPrefix is the longest prefix OverlayName makes, leaving 149 of
	// Kafka's 249 bytes for the rest of the topic name.
	maxPrefix = 100
	// prefixEnv is the broker service's variable Defaults reads.
	prefixEnv = "TOPIC_PREFIX"
)

// env are the variables that name a prefix or topics, in both engines.
var env = []string{prefixEnv, "KAFKA_TOPIC_PREFIX", "KAFKA_TOPIC", "KAFKA_TOPICS"}

// names is what Kafka and Redpanda share: how a prefix is named and
// written in a client's environment.
type names struct{}

// Defaults reads TOPIC_PREFIX from the clients, else the broker's. Brokers
// have no user or password here.
func (names) Defaults(server, clients datastore.Env) datastore.Config {
	if p := clients(prefixEnv); p != "" {
		return datastore.Config{Name: p}
	}
	return datastore.Config{Name: server(prefixEnv)}
}

// OverlayName is "<base>--<instance>", cut to 100 bytes with a hash.
func (names) OverlayName(base, instance string) string {
	return datastore.Joined(base, instance, sep, maxPrefix)
}

// Owns reports whether name is a worktree's prefix of base.
func (names) Owns(base, name string) bool {
	return datastore.OwnsJoined(base, name, sep, maxPrefix)
}

// Rewrite gives each topic name in value, a comma-separated list of one
// or more, that starts with from and a dot the prefix to instead.
func (names) Rewrite(value, from, to string) (string, bool) {
	parts := strings.Split(value, ",")
	changed := false
	for i, p := range parts {
		name := strings.TrimSpace(p)
		rest, ok := strings.CutPrefix(name, from+dot)
		if !ok || !validTopic(name) {
			continue
		}
		parts[i] = strings.Replace(p, name, to+dot+rest, 1)
		changed = true
	}
	if !changed {
		return value, false
	}
	return strings.Join(parts, ","), true
}

// HostEnv is TOPIC_PREFIX. The broker's address isn't the store's.
func (names) HostEnv(_ datastore.Config, _ int, ref string) []string {
	return []string{prefixEnv + "=" + ref}
}

// validTopic reports whether s is a legal Kafka topic name.
func validTopic(s string) bool {
	if s == "" || len(s) > 249 || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// Engine is Kafka.
type Engine struct{ names }

// Info implements datastore.Engine.
func (Engine) Info() datastore.Info {
	return datastore.Info{
		Name: "kafka", Title: "Kafka", Kind: datastore.KindStream,
		Images: []string{"apache/kafka", "bitnami/kafka", "bitnamilegacy/kafka", "confluentinc/cp-kafka"},
		Port:   9092, Unit: "topic prefix", Modes: []string{datastore.ModeFresh}, Env: slices.Clone(env),
	}
}

// Admin runs kafka-topics in the broker's container.
func (Engine) Admin(s datastore.Server) datastore.Admin {
	return admin{s: s, b: kafkaTopics{exec: s.Exec, addr: bootstrap(s)}}
}

// Redpanda is Redpanda.
type Redpanda struct{ names }

// Info implements datastore.Engine.
func (Redpanda) Info() datastore.Info {
	return datastore.Info{
		Name: "redpanda", Title: "Redpanda", Kind: datastore.KindStream,
		Images: []string{"redpandadata/redpanda", "vectorized/redpanda"},
		Port:   9092, Unit: "topic prefix", Modes: []string{datastore.ModeFresh}, Env: slices.Clone(env),
	}
}

// Admin runs rpk in the broker's container.
func (Redpanda) Admin(s datastore.Server) datastore.Admin {
	return admin{s: s, b: rpk{exec: s.Exec, addr: bootstrap(s)}}
}

// bootstrap is where the tools reach the broker from inside its container:
// the bootstrap option, else localhost and the client port.
func bootstrap(s datastore.Server) string {
	if a := s.Options["bootstrap"]; a != "" {
		return a
	}
	return "localhost:" + strconv.Itoa(s.Port)
}
