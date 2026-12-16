// Package engines lists every datastore engine displacer knows. Adding an
// engine is one line here; see internal/datastore/README.md.
package engines

import (
	"slices"
	"strings"

	"displacer.sh/displacer/internal/datastore"
	"displacer.sh/displacer/internal/datastore/clickhouse"
	"displacer.sh/displacer/internal/datastore/dynamodb"
	"displacer.sh/displacer/internal/datastore/kafka"
	"displacer.sh/displacer/internal/datastore/mongo"
	"displacer.sh/displacer/internal/datastore/mysql"
	"displacer.sh/displacer/internal/datastore/nats"
	"displacer.sh/displacer/internal/datastore/postgres"
	"displacer.sh/displacer/internal/datastore/rabbitmq"
	"displacer.sh/displacer/internal/datastore/redis"
	"displacer.sh/displacer/internal/datastore/s3"
)

// All is every engine, in the order people see them.
func All() []datastore.Engine {
	return []datastore.Engine{
		postgres.Engine{},
		mysql.Engine{},
		mysql.MariaDB{},
		mongo.Engine{},
		clickhouse.Engine{},
		redis.Redis(),
		redis.Valkey(),
		redis.KeyDB(),
		dynamodb.Engine{},
		s3.MinIO{},
		s3.Garage{},
		s3.SeaweedFS{},
		s3.RustFS{},
		kafka.Engine{},
		kafka.Redpanda{},
		rabbitmq.Engine{},
		nats.Engine{},
	}
}

// Default is the engine a service with x-displacer.database gets when it
// names none and its image matches none.
const Default = "postgres"

// Named is the engine called name, if there is one.
func Named(name string) (datastore.Engine, bool) {
	for _, e := range All() {
		if e.Info().Name == name {
			return e, true
		}
	}
	return nil, false
}

// ForImage is the engine whose images include ref's repository, if any.
func ForImage(ref string) (datastore.Engine, bool) {
	repo := datastore.ImageRepo(ref)
	for _, e := range All() {
		if slices.Contains(e.Info().Images, repo) {
			return e, true
		}
	}
	return nil, false
}

// Names lists the engines' names, for messages.
func Names() string {
	var out []string
	for _, e := range All() {
		out = append(out, e.Info().Name)
	}
	return strings.Join(out, ", ")
}
