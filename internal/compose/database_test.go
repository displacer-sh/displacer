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
		"engine": "services: {db: {image: x, x-displacer: {database: {engine: mysql}}}}",
		"mode":   "services: {db: {image: x, x-displacer: {database: {mode: clone}}}}",
		"fork":   "services: {db: {image: x, x-displacer: {fork: always}}}",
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
