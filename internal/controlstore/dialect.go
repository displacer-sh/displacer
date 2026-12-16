package controlstore

import (
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// Dialect is the SQL a Store's database speaks. Extensions that keep
// their own tables through [Store.DB] and [Store.InTx] write their
// queries with ? placeholders and pass them through [Store.Rebind], and
// pick column types by [Store.Dialect] where the two differ: BLOB is
// BYTEA on Postgres, INTEGER is BIGINT, and AUTOINCREMENT is an identity
// column. New rows' IDs come back with INSERT … RETURNING, which both
// speak: the Postgres driver has no LastInsertId.
type Dialect int

const (
	// SQLite is a database file: laptops and a team of one.
	SQLite Dialect = iota + 1
	// Postgres is a postgres:// URL: the hosted control plane.
	Postgres
)

func (d Dialect) String() string {
	switch d {
	case SQLite:
		return "sqlite"
	case Postgres:
		return "postgres"
	}
	return "dialect(" + strconv.Itoa(int(d)) + ")"
}

// Rebind rewrites a query's ? placeholders into the dialect's: $1, $2, …
// for Postgres, unchanged for SQLite. A ? inside a quoted string or
// identifier is left alone.
func (d Dialect) Rebind(query string) string {
	if d != Postgres || !strings.Contains(query, "?") {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 8)
	n := 0
	var quote byte
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '?':
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// Dialect reports the SQL the store's database speaks.
func (s *Store) Dialect() Dialect { return s.dialect }

// Rebind is s.Dialect().Rebind(query).
func (s *Store) Rebind(query string) string { return s.dialect.Rebind(query) }

// IsUniqueViolation reports whether err is a unique or primary key
// constraint failing, in either dialect.
func IsUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code == "23505"
	}
	// modernc's errors carry SQLite's extended codes, but their text is
	// the stable part: "constraint failed: UNIQUE constraint failed: …".
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// retryable reports whether a Postgres transaction failed only because
// it lost a race with another, so running it again may succeed:
// serialization failure or deadlock.
func retryable(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && (pe.Code == "40001" || pe.Code == "40P01")
}
