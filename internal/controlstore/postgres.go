package controlstore

import (
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// openPostgres opens a pool on the Postgres database at a postgres:// URL.
// The URL may set any of libpq's options, search_path among them, to keep
// the store's tables in a schema of their own.
//
// A transaction waits up to the busy timeout for a row or table lock
// another holds (lock_timeout), unless the URL sets its own. [Store.InTx]
// runs SERIALIZABLE and retries lost races, which stands in for SQLite's
// single writer.
func openPostgres(addr string) (*Store, error) {
	cfg, err := pgx.ParseConfig(addr)
	if err != nil {
		// pgx's error quotes the URL, password and all.
		return nil, fmt.Errorf("%w: database URL does not parse", ErrInvalid)
	}
	if _, ok := cfg.RuntimeParams["lock_timeout"]; !ok {
		cfg.RuntimeParams["lock_timeout"] = fmt.Sprint(busyTimeout.Milliseconds())
	}
	db := stdlib.OpenDB(*cfg)
	return &Store{db: db, dialect: Postgres}, nil
}
