// Package storetest gives tests a fresh control-plane database address on
// each backend [controlstore.Open] supports, so a suite runs on both.
//
// Postgres reads DISPLACER_TEST_DATABASE_URL and skips the test when it's
// unset, so `go test` passes on a machine with no Postgres. Each address
// is a schema of its own, made for the test and dropped when it ends, so
// tests run in parallel against one database. For the repo's dev
// database:
//
//	DISPLACER_TEST_DATABASE_URL='postgres://displacer:dev@127.0.0.1:15433/displacer?sslmode=disable'
package storetest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // the "pgx" database/sql driver
)

// EnvVar names the Postgres database tests use.
const EnvVar = "DISPLACER_TEST_DATABASE_URL"

// Backend is one kind of database a Store can open.
type Backend struct {
	// Name is "sqlite" or "postgres", for subtest names.
	Name string
	// Addr returns a fresh, empty database's address for t, or skips t
	// when the backend isn't available.
	Addr func(t testing.TB) string
}

// Backends lists every backend, SQLite first.
func Backends() []Backend {
	return []Backend{{"sqlite", SQLite}, {"postgres", Postgres}}
}

// SQLite returns the path of a database file in a directory t removes.
func SQLite(t testing.TB) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "control.db")
}

// Postgres returns the URL of a new, empty schema of the test database,
// dropped when t ends, or skips t when EnvVar is unset. Close every Store
// on it first: t.Cleanup runs later registrations first.
func Postgres(t testing.TB) string {
	t.Helper()
	base := os.Getenv(EnvVar)
	if base == "" {
		t.Skip(EnvVar + " is unset: skipping a test that needs Postgres")
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("parse %s: %v", EnvVar, err)
	}
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatalf("open %s: %v", EnvVar, err)
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	schema := "cs_" + hex.EncodeToString(b)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		_ = admin.Close()
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Logf("drop schema %s: %v", schema, err)
		}
		_ = admin.Close()
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}
