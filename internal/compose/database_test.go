package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoad_Database_DefaultsFromEnvironment(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  db:
    image: postgres
    environment: {POSTGRES_USER: app, POSTGRES_PASSWORD: secret}
    x-displacer: {database: {env: [APP_DB, DB_NAME]}}
  api:
    image: api
    x-displacer: {fork: never}
`)
	got := p.Services["db"].Database
	want := &Database{Engine: EnginePostgres, Name: "app", Mode: ModeCopy, User: "app", Password: "secret",
		Env: []string{"POSTGRES_DB", "PGDATABASE", "DATABASE_URL", "DB_NAME", "APP_DB"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("database = %+v, want %+v", got, want)
	}
	if p.Services["api"].Database != nil || p.Services["api"].Fork != ForkNever {
		t.Errorf("api = %+v", p.Services["api"])
	}
	if dbs := p.Databases(); !reflect.DeepEqual(dbs, []string{"db"}) {
		t.Errorf("databases = %v", dbs)
	}
}

func TestLoad_Database_ExplicitFields(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  db:
    image: postgres
    environment: {POSTGRES_DB: ignored}
    x-displacer: {database: {engine: postgres, name: shop, mode: fresh, user: u, password: p}}
`)
	d := p.Services["db"].Database
	if d.Name != "shop" || d.Mode != ModeFresh || d.User != "u" || d.Password != "p" {
		t.Errorf("database = %+v", d)
	}
}

func TestLoad_InvalidDatabase_Errors(t *testing.T) {
	t.Parallel()
	for name, yml := range map[string]string{
		"engine":        "services: {db: {image: x, x-displacer: {database: {engine: oracle}}}}",
		"mode":          "services: {db: {image: x, x-displacer: {database: {mode: clone}}}}",
		"mode for kind": "services: {db: {image: apache/kafka, environment: {TOPIC_PREFIX: app}, x-displacer: {database: {mode: copy}}}}",
		"no name":       "services: {db: {image: minio/minio, x-displacer: {database: {}}}}",
		"fork":          "services: {db: {image: x, x-displacer: {fork: always}}}",
	} {
		t.Run(name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "compose.yaml")
			if err := os.WriteFile(f, []byte(yml), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(f); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestLoad_Database_EngineFromImage_DefaultsFromServerAndClients(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  cache:
    image: valkey/valkey:9
    x-displacer: {database: {}}
  dynamo:
    image: amazon/dynamodb-local:3.3.2
    command: ["-jar", "DynamoDBLocal.jar", "-dbPath", "/data"]
    x-displacer: {database: {options: {region: eu-west-1}}}
  api:
    image: api
    depends_on: [cache, dynamo]
    environment: {AWS_ACCESS_KEY_ID: devkey, REDIS_URL: "redis://cache:6379/0"}
`)
	cache, dynamo := p.Services["cache"].Database, p.Services["dynamo"].Database
	if cache.Engine != "valkey" || cache.Name != "0" || cache.Mode != ModeFresh {
		t.Errorf("cache = %+v; want valkey, database 0, fresh by default", cache)
	}
	if dynamo.Engine != "dynamodb" || dynamo.Name != "devkey" || dynamo.Mode != ModeCopy || dynamo.Options["region"] != "eu-west-1" {
		t.Errorf("dynamo = %+v; want dynamodb, the client's key, copy, the file's region", dynamo)
	}
}

func TestUsesDatabase_DependsOnOrHostPort_Detected(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  db: {image: postgres, expose: ["5432"]}
  api: {image: a, depends_on: [db]}
  worker: {image: w, environment: {DATABASE_URL: "postgres://u:p@db:5432/app"}}
  other: {image: o, environment: {A: "mydb:5432", B: "db:54321", C: "db"}}
`)
	for svc, want := range map[string]bool{"api": true, "worker": true, "other": false, "db": false} {
		if got := p.UsesDatabase(svc, "db"); got != want {
			t.Errorf("UsesDatabase(%s) = %v, want %v", svc, got, want)
		}
	}
	if got := p.DatabaseUsers("db"); !reflect.DeepEqual(got, []string{"api", "worker"}) {
		t.Errorf("users = %v", got)
	}
}
