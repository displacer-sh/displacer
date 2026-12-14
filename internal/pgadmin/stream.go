package pgadmin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"
)

// KeptName is the name database name is kept aside under at t:
// "<name>_kept_<time>", fitted to Postgres's identifier limit.
func KeptName(name string, t time.Time) string {
	return Name(name + "_kept_" + t.UTC().Format("20060102_150405"))
}

// Wait returns once the server answers over Host, or ctx ends. A fresh
// container's first server, the one initdb runs, listens on no TCP port
// and restarts once its scripts are done, so answering over Host means the
// real server is up.
func (s Server) Wait(ctx context.Context) error {
	for {
		_, err := s.Psql(ctx, "SELECT 1")
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("postgres not ready: %w", err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// errNoStream refuses a dump or restore on a Server without Stream.
var errNoStream = errors.New("this server can't stream dumps")

// Dump writes database db as pg_dump's custom format to w.
func (s Server) Dump(ctx context.Context, db string, w io.Writer) error {
	if s.Stream == nil {
		return errNoStream
	}
	return s.Stream(ctx, []string{"pg_dump", "-U", s.User, "-Fc", db}, s.env(), nil, w)
}

// HasTables reports whether database db holds any table, view or
// sequence outside the system schemas.
func (s Server) HasTables(ctx context.Context, db string) (bool, error) {
	out, err := s.PsqlIn(ctx, db, `SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg_toast%' AND c.relkind IN ('r', 'v', 'm', 'S', 'p')`)
	if err != nil {
		return false, err
	}
	n, _ := strconv.Atoi(out)
	return n > 0, nil
}

// Replace makes db a fresh database owned by owner holding the dump r, and
// returns the name the old one was kept under, or "" if there was none
// worth keeping. Objects are restored as owner (--role), whoever owned them
// where the dump came from. Sessions on the old database are ended.
func (s Server) Replace(ctx context.Context, db, owner string, r io.Reader, now time.Time) (string, error) {
	if s.Stream == nil {
		return "", errNoStream
	}
	kept := ""
	exists, err := s.Exists(ctx, db)
	if err != nil {
		return "", err
	}
	if exists {
		full, err := s.HasTables(ctx, db)
		if err != nil {
			return "", err
		}
		if _, err := s.Psql(ctx, fmt.Sprintf("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = %s AND pid <> pg_backend_pid()", Literal(db))); err != nil {
			return "", err
		}
		if full {
			kept = KeptName(db, now)
			_, err = s.Psql(ctx, fmt.Sprintf("ALTER DATABASE %s RENAME TO %s", Ident(db), Ident(kept)))
		} else {
			err = s.Drop(ctx, db)
		}
		if err != nil {
			return "", err
		}
	}
	if err := s.Create(ctx, db, owner, ""); err != nil {
		return kept, err
	}
	cmd := []string{"pg_restore", "-U", s.User, "--no-owner", "--no-acl", "--exit-on-error", "--role=" + owner, "-d", db}
	if err := s.Stream(ctx, cmd, s.env(), r, io.Discard); err != nil {
		return kept, fmt.Errorf("restore %s: %w", db, err)
	}
	return kept, nil
}
