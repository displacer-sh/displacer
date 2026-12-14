package controlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite" // the "sqlite" database/sql driver, pure Go
)

// busyTimeout is how long a writer waits for another writer's lock.
const busyTimeout = 10 * time.Second

// Errors the store returns, wrapped with detail. Callers match them with
// errors.Is.
var (
	// ErrNotFound means nothing matched the lookup.
	ErrNotFound = errors.New("controlstore: not found")
	// ErrConflict means a record doesn't extend its team's head: its seq
	// isn't the next one, or its prev hash isn't the head's hash.
	ErrConflict = errors.New("controlstore: record does not extend the head")
	// ErrStaleVersion means an envelope's version isn't newer than every
	// version stored for its environment.
	ErrStaleVersion = errors.New("controlstore: envelope version is not newer")
	// ErrInvalid means an argument was empty or out of range.
	ErrInvalid = errors.New("controlstore: invalid argument")
)

// Store is an open control-plane database. It's safe for concurrent use.
type Store struct {
	db *sql.DB
}

// Open opens or creates the database at path, with mode 0600, and brings
// its schema up to date. It refuses a path with "?" or "#", which the
// driver would read as options, and a database a newer build made.
//
// Transactions begin with SQLite's write lock (_txlock=immediate), so a
// transaction that reads and then writes can't lose a race to another
// writer partway through. Foreign keys are on, the journal is WAL and
// syncs are NORMAL, which is durable across a crash of the process.
func Open(ctx context.Context, path string) (*Store, error) {
	if path == "" || strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("%w: database path %q", ErrInvalid, path)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create database file: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("create database file: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, fmt.Errorf("chmod database file: %w", err)
	}

	q := url.Values{}
	q.Set("_txlock", "immediate")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(NORMAL)")
	db, err := sql.Open("sqlite", path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// DB returns the open database, for tables kept beside the control
// plane's own: an extension's, such as invites and enrollment requests.
// It's safe for concurrent use. Don't close it: the Store does. Writes
// that read first belong in [Store.InTx].
func (s *Store) DB() *sql.DB { return s.db }

// InTx runs fn in a write transaction, committing if fn returns nil and
// rolling back otherwise. The transaction holds SQLite's write lock from
// the start, so fn's reads and writes are atomic against every other
// writer. fn must use tx. A write through [Store.DB] or the Store's other
// methods would wait for the lock fn holds and fail after the busy
// timeout, and a read through them wouldn't see fn's writes.
func (s *Store) InTx(ctx context.Context, fn func(tx *sql.Tx) error) error { return s.inTx(ctx, fn) }

// inTx is [Store.InTx], for the store's own methods.
func (s *Store) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// nanos is t as stored: Unix nanoseconds.
func nanos(t time.Time) int64 { return t.UnixNano() }

// fromNanos is a stored time, in UTC.
func fromNanos(n int64) time.Time { return time.Unix(0, n).UTC() }

// sqlLimit maps limit <= 0 to no limit.
func sqlLimit(limit int) int {
	if limit <= 0 {
		return -1
	}
	return limit
}
