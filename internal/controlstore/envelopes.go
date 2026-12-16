package controlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
)

// Envelope is one version of a team environment's sealed contents, kept
// as opaque bytes: the store can't open it.
type Envelope struct {
	// Team is the team the environment belongs to.
	Team string
	// Env is the environment's name.
	Env string
	// Version is the envelope's version, from 1.
	Version uint64
	// Raw is the sealed envelope as the caller encoded it.
	Raw []byte
}

// PutEnvelope stores a new version of env's envelope. version must be
// greater than every version already stored, or it returns ErrStaleVersion.
// Older versions are kept until DeleteEnvelopes.
func (s *Store) PutEnvelope(ctx context.Context, team, env string, version uint64, raw []byte) error {
	switch {
	case team == "" || env == "":
		return fmt.Errorf("%w: empty team or env", ErrInvalid)
	case version == 0 || version > math.MaxInt64:
		return fmt.Errorf("%w: version %d", ErrInvalid, version)
	case raw == nil:
		return fmt.Errorf("%w: nil envelope", ErrInvalid)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var latest sql.NullInt64
		if err := tx.QueryRowContext(ctx,
			s.Rebind(`SELECT MAX(version) FROM envelopes WHERE team = ? AND env = ?`), team, env).
			Scan(&latest); err != nil {
			return fmt.Errorf("query envelope version: %w", err)
		}
		if latest.Valid && int64(version) <= latest.Int64 {
			return fmt.Errorf("%w: %d, have %d", ErrStaleVersion, version, latest.Int64)
		}
		if _, err := tx.ExecContext(ctx,
			s.Rebind(`INSERT INTO envelopes (team, env, version, raw) VALUES (?, ?, ?, ?)`),
			team, env, int64(version), raw); err != nil {
			return fmt.Errorf("insert envelope: %w", err)
		}
		return nil
	})
}

// Envelope returns the latest version of env's envelope, or ErrNotFound.
func (s *Store) Envelope(ctx context.Context, team, env string) (Envelope, error) {
	e := Envelope{Team: team, Env: env}
	var version int64
	err := s.db.QueryRowContext(ctx,
		s.Rebind(`SELECT version, raw FROM envelopes WHERE team = ? AND env = ?
		 ORDER BY version DESC LIMIT 1`), team, env).Scan(&version, &e.Raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Envelope{}, ErrNotFound
	}
	if err != nil {
		return Envelope{}, fmt.Errorf("query envelope: %w", err)
	}
	e.Version = uint64(version)
	return e, nil
}

// DeleteEnvelopes removes every version of env's envelope and reports how
// many were removed.
func (s *Store) DeleteEnvelopes(ctx context.Context, team, env string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		s.Rebind(`DELETE FROM envelopes WHERE team = ? AND env = ?`), team, env)
	if err != nil {
		return 0, fmt.Errorf("delete envelopes: %w", err)
	}
	return res.RowsAffected()
}
