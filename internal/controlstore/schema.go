package controlstore

import (
	"context"
	"database/sql"
	"fmt"
)

// migrations are applied in order; migration i brings the schema to
// version i+1. Never edit one that has shipped: add another.
var migrations = []string{
	`CREATE TABLE records (
		team      TEXT    NOT NULL,
		seq       INTEGER NOT NULL CHECK (seq > 0),
		hash      BLOB    NOT NULL,
		prev_hash BLOB    NOT NULL,
		raw       BLOB    NOT NULL,
		PRIMARY KEY (team, seq)
	) WITHOUT ROWID;

	CREATE TABLE envelopes (
		team    TEXT    NOT NULL,
		env     TEXT    NOT NULL,
		version INTEGER NOT NULL,
		raw     BLOB    NOT NULL,
		PRIMARY KEY (team, env, version)
	) WITHOUT ROWID;

	CREATE TABLE invites (
		code_hash TEXT    PRIMARY KEY,
		team      TEXT    NOT NULL,
		person_id TEXT    NOT NULL,
		identity  TEXT    NOT NULL,
		created   INTEGER NOT NULL,
		expires   INTEGER NOT NULL,
		redeemed  INTEGER
	);
	CREATE INDEX invites_team ON invites (team);

	CREATE TABLE enrollments (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		team            TEXT    NOT NULL,
		kind            TEXT    NOT NULL CHECK (kind IN ('device', 'machine')),
		code_hash       TEXT    NOT NULL,
		public_key      BLOB    NOT NULL,
		tls_fingerprint TEXT    NOT NULL,
		name            TEXT    NOT NULL,
		words           TEXT    NOT NULL,
		requested       INTEGER NOT NULL,
		status          TEXT    NOT NULL
			CHECK (status IN ('pending', 'approved', 'refused', 'expired')),
		resolved        INTEGER
	);
	CREATE INDEX enrollments_team_status ON enrollments (team, status, requested);

	CREATE TABLE audit (
		id     INTEGER PRIMARY KEY AUTOINCREMENT,
		team   TEXT    NOT NULL,
		time   INTEGER NOT NULL,
		actor  TEXT    NOT NULL,
		action TEXT    NOT NULL,
		detail TEXT
	);
	CREATE INDEX audit_team_time ON audit (team, time, id);`,
}

// SchemaVersion is the schema version this build writes.
func SchemaVersion() int { return len(migrations) }

// migrate applies the migrations the database has not had yet.
func (s *Store) migrate(ctx context.Context) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
			return fmt.Errorf("create schema_version: %w", err)
		}
		var have int
		err := tx.QueryRowContext(ctx, `SELECT version FROM schema_version`).Scan(&have)
		switch {
		case err == sql.ErrNoRows:
			if _, err := tx.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (0)`); err != nil {
				return fmt.Errorf("init schema_version: %w", err)
			}
		case err != nil:
			return fmt.Errorf("read schema_version: %w", err)
		}
		if have > len(migrations) {
			return fmt.Errorf("database schema version %d is newer than this build knows (%d): upgrade displacer. It won't open a database a newer version made", have, len(migrations))
		}
		for i := have; i < len(migrations); i++ {
			if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
				return fmt.Errorf("migration %d: %w", i+1, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE schema_version SET version = ?`, len(migrations)); err != nil {
			return fmt.Errorf("write schema_version: %w", err)
		}
		return nil
	})
}

// version reports the database's schema version.
func (s *Store) version(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, `SELECT version FROM schema_version`).Scan(&v)
	return v, err
}
