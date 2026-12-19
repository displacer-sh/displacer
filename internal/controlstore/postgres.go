package controlstore

import (
	"fmt"
	"time"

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
// pgIdleConns and pgIdleTime are how many idle connections the pool
// keeps, and for how long.
const (
	pgIdleConns = 10
	pgIdleTime  = 5 * time.Minute
)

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
	// database/sql keeps 2 idle connections by default, so a page's few
	// parallel requests opened new ones and closed them again. Keep
	// enough for those, and let them go once the app has been quiet.
	db.SetMaxIdleConns(pgIdleConns)
	db.SetConnMaxIdleTime(pgIdleTime)
	return &Store{db: db, dialect: Postgres}, nil
}
