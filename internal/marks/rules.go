package marks

// markRule says which mark a service gets. A key matches an image whose
// repository's last segment is the key or starts with key + "-" (redis,
// redis-stack); a key ending in "/" matches the repository's owner
// (bitnami/ is never one: its images are named for what they run).
type markRule struct {
	slug, cat string
	keys      []string
}

// markRules are tried in order. slug "" keeps the category glyph where the
// mark's owner forbids this use (brands.go lists them). Category "base"
// marks a distro image: a build's FROM line names one only when nothing
// better is there.
var markRules = []markRule{
	{"postgresql", "db", []string{"postgres", "postgresql", "postgis/", "pgvector/"}},
	{"timescale", "db", []string{"timescaledb", "timescale/"}},
	{"supabase", "db", []string{"supabase/"}},
	{"mysql", "db", []string{"mysql"}},
	{"mariadb", "db", []string{"mariadb"}},
	{"", "db", []string{"mssql/"}}, // Microsoft: logos need an express licence
	{"oracle", "db", []string{"oracle", "gvenzl/"}},
	{"cockroachlabs", "db", []string{"cockroach", "cockroachdb/"}},
	{"mongodb", "db", []string{"mongo", "mongodb", "mongodb/"}},
	{"apachecassandra", "db", []string{"cassandra"}},
	{"scylladb", "db", []string{"scylla", "scylladb/"}},
	{"couchbase", "db", []string{"couchbase"}},
	{"neo4j", "db", []string{"neo4j"}},
	{"surrealdb", "db", []string{"surrealdb"}},
	{"clickhouse", "db", []string{"clickhouse", "clickhouse/"}},
	{"influxdb", "db", []string{"influxdb"}},
	{"redis", "cache", []string{"redis", "redis/"}},
	{"", "cache", []string{"valkey", "valkey/"}}, // Valkey: the logo may not be recoloured
	{"dragonfly", "cache", []string{"dragonfly", "dragonflydb/"}},
	{"memcached", "cache", []string{"memcached"}},
	{"etcd", "cache", []string{"etcd"}},
	{"consul", "cache", []string{"consul"}},
	{"rabbitmq", "queue", []string{"rabbitmq"}},
	{"apachekafka", "queue", []string{"kafka", "cp-kafka"}},
	{"redpanda", "queue", []string{"redpanda", "redpandadata/"}},
	{"natsdotio", "queue", []string{"nats"}},
	{"apachepulsar", "queue", []string{"pulsar", "apachepulsar/"}},
	{"temporal", "queue", []string{"temporalio/"}},
	{"elasticsearch", "search", []string{"elasticsearch"}},
	{"opensearch", "search", []string{"opensearch", "opensearchproject/"}},
	{"meilisearch", "search", []string{"meilisearch", "getmeili/"}},
	{"typesense", "search", []string{"typesense", "typesense/"}},
	{"qdrant", "search", []string{"qdrant"}},
	{"minio", "storage", []string{"minio"}},
	{"garage", "storage", []string{"garage", "dxflrs/"}},
	{"localstack", "storage", []string{"localstack", "localstack/"}},
	{"ceph", "storage", []string{"ceph"}},
	{"nginx", "web", []string{"nginx", "nginxinc/"}},
	{"caddy", "web", []string{"caddy"}},
	{"traefikproxy", "web", []string{"traefik"}},
	{"haproxy", "web", []string{"haproxy"}},
	{"envoyproxy", "web", []string{"envoy", "envoyproxy/"}},
	{"kong", "web", []string{"kong"}},
	{"apache", "web", []string{"httpd"}},
	{"apachetomcat", "web", []string{"tomcat"}},
	{"", "events", []string{"grafana", "grafana/"}}, // Grafana Labs: a trademark licence
	{"prometheus", "events", []string{"prometheus", "prom/"}},
	{"jaeger", "events", []string{"jaegertracing/"}},
	{"opentelemetry", "events", []string{"opentelemetry-collector", "otel/"}},
	{"sentry", "events", []string{"sentry", "getsentry/"}},
	{"kibana", "events", []string{"kibana"}},
	{"keycloak", "auth", []string{"keycloak"}},
	{"authelia", "auth", []string{"authelia"}},
	{"vault", "auth", []string{"vault"}},
	{"mailpit", "mail", []string{"mailpit", "axllent/"}},
	{"n8n", "app", []string{"n8n", "n8nio/"}},
	{"apacheairflow", "app", []string{"airflow"}},
	{"jupyter", "app", []string{"jupyter/"}},
	{"metabase", "app", []string{"metabase"}},
	{"apachesuperset", "app", []string{"superset"}},
	{"gitea", "app", []string{"gitea"}},
	{"gitlab", "app", []string{"gitlab-ce", "gitlab-ee", "gitlab/"}},
	{"jenkins", "app", []string{"jenkins"}},
	{"sonarqube", "app", []string{"sonarqube"}},
	{"portainer", "app", []string{"portainer/"}},
	{"wordpress", "app", []string{"wordpress"}},
	{"ghost", "app", []string{"ghost"}},
	{"strapi", "app", []string{"strapi"}},
	{"directus", "app", []string{"directus"}},
	{"pocketbase", "app", []string{"pocketbase"}},
	{"appwrite", "app", []string{"appwrite"}},
	{"hasura", "app", []string{"hasura/"}},
	{"go", "runtime", []string{"golang"}},
	{"nodedotjs", "runtime", []string{"node"}},
	{"bun", "runtime", []string{"bun", "oven/"}},
	{"deno", "runtime", []string{"deno"}},
	{"python", "runtime", []string{"python", "astral-sh/"}},
	{"ruby", "runtime", []string{"ruby"}},
	{"rust", "runtime", []string{"rust"}},
	{"php", "runtime", []string{"php", "composer"}},
	{"openjdk", "runtime", []string{"eclipse-temurin", "openjdk", "amazoncorretto", "maven", "gradle"}},
	{"dotnet", "runtime", []string{"dotnet/"}},
	{"elixir", "runtime", []string{"elixir", "hexpm/"}},
	{"erlang", "runtime", []string{"erlang"}},
	{"swift", "runtime", []string{"swift"}},
	{"dart", "runtime", []string{"dart"}},
	{"haskell", "runtime", []string{"haskell"}},
	{"clojure", "runtime", []string{"clojure"}},
	{"alpinelinux", "base", []string{"alpine"}},
	{"debian", "base", []string{"debian"}},
	{"ubuntu", "base", []string{"ubuntu"}},
	{"fedora", "base", []string{"fedora"}},
	{"redhat", "base", []string{"ubi8", "ubi9", "ubi10"}},
	{"docker", "base", []string{"docker"}},
}

// portCats picks a category from a container's well-known port when no
// image matches.
var portCats = map[int]string{
	5432: "db", 3306: "db", 27017: "db", 9042: "db", 7687: "db", 8123: "db", 1433: "db", 26257: "db", 8086: "db",
	6379: "cache", 11211: "cache", 2379: "cache",
	5672: "queue", 9092: "queue", 4222: "queue", 6650: "queue", 7233: "queue",
	9200: "search", 7700: "search", 8108: "search", 6333: "search",
	9000: "storage", 3900: "storage",
	9090: "events", 4317: "events", 16686: "events",
	8200: "auth",
	1025: "mail", 8025: "mail",
}

// nameCats picks a category from a word of the service's name when
// neither image nor port does.
var nameCats = map[string]string{
	"db": "db", "database": "db", "postgres": "db", "pg": "db", "mysql": "db", "mongo": "db",
	"cache": "cache", "redis": "cache", "valkey": "cache", "kv": "cache", "memcached": "cache",
	"queue": "queue", "mq": "queue", "broker": "queue", "kafka": "queue", "events": "queue",
	"search": "search", "typesense": "search",
	"s3": "storage", "storage": "storage", "blob": "storage", "garage": "storage", "localstack": "storage",
	"proxy": "web", "gateway": "web", "router": "web", "lb": "web", "web": "web", "frontend": "web", "www": "web", "site": "web",
	"metrics": "events", "otel": "events", "logs": "events", "loki": "events", "tracing": "events",
	"auth": "auth", "sso": "auth", "vault": "auth",
	"mail": "mail", "smtp": "mail", "mailpit": "mail", "mailhog": "mail",
}

// catTitles name the category glyphs, for the tooltip (Title).
var catTitles = map[string]string{
	"db": "Database", "cache": "Cache", "queue": "Queue", "search": "Search", "storage": "Object storage",
	"web": "Web", "events": "Observability", "auth": "Auth", "mail": "Mail", "app": "App",
	"runtime": "Built from source", "box": "Container",
}
