package controlstore

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// openTest opens a Store on a fresh file, closed when the test ends.
func openTest(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "control.db")
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func TestOpen_NewFile_Mode0600(t *testing.T) {
	t.Parallel()
	_, path := openTest(t)
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %o, want 600", got)
	}
}

func TestOpen_ExistingLooseFile_TightensTo0600(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "control.db")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	fi, _ := os.Stat(path)
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %o, want 600", got)
	}
}

func TestOpen_Twice_MigrationsIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, path := openTest(t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s2, err := Open(ctx, path)
		if err != nil {
			t.Fatalf("reopen %d: %v", i, err)
		}
		v, err := s2.version(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if v != SchemaVersion() {
			t.Errorf("version = %d, want %d", v, SchemaVersion())
		}
		if err := s2.migrate(ctx); err != nil {
			t.Errorf("migrate again: %v", err)
		}
		s2.Close()
	}
}

func TestOpen_NewerSchema_Refused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, path := openTest(t)
	if _, err := s.db.ExecContext(ctx, `UPDATE schema_version SET version = 999`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s2, err := Open(ctx, path); err == nil {
		s2.Close()
		t.Fatal("Open accepted a newer schema")
	}
}

func TestOpen_BadPath_Error(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"", filepath.Join(t.TempDir(), "a?b"), filepath.Join(t.TempDir(), "no", "such", "dir", "x.db")} {
		if s, err := Open(context.Background(), p); err == nil {
			s.Close()
			t.Errorf("Open(%q) succeeded", p)
		}
	}
}

func TestOpen_WALAndForeignKeys_On(t *testing.T) {
	t.Parallel()
	s, _ := openTest(t)
	ctx := context.Background()
	var mode string
	if err := s.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode = %q", mode)
	}
	var fk int
	if err := s.db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d", fk)
	}
}

func TestOpen_Reopen_KeepsEverything(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, path := openTest(t)
	now := time.Now()

	mustAppend(t, s, "t1", 1, nil)
	mustAppend(t, s, "t1", 2, hashOf("t1", 1))
	if err := s.PutEnvelope(ctx, "t1", "dev", 3, []byte("sealed")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Audit(ctx, Entry{Team: "t1", Time: now, Actor: "a", Action: "x"}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if seq, _, ok, _ := s.Head(ctx, "t1"); !ok || seq != 2 {
		t.Errorf("head = %d, %v", seq, ok)
	}
	if e, err := s.Envelope(ctx, "t1", "dev"); err != nil || e.Version != 3 {
		t.Errorf("envelope = %+v, %v", e, err)
	}
	if got, _ := s.AuditSince(ctx, "t1", time.Time{}, 0); len(got) != 1 {
		t.Errorf("audit entries = %d", len(got))
	}
}
