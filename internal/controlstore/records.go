package controlstore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
)

// Record is one entry of a team's signed log, as the caller stored it.
type Record struct {
	// Team is the team whose log it's in.
	Team string
	// Seq is its place in the log, from 1.
	Seq uint64
	// Hash is the record's hash, as the caller computed it.
	Hash []byte
	// PrevHash is the hash of the record before it, empty for the first.
	PrevHash []byte
	// Raw is the record as the caller encoded it.
	Raw []byte
}

// AppendRecord adds a record to team's log. seq must be the head's seq
// plus one (1 for an empty log) and prevHash must equal the head's hash
// (empty for the first record), or it returns ErrConflict. Of concurrent
// appenders of the same seq, exactly one succeeds. It doesn't check that
// hash is raw's hash: that's the caller's job.
func (s *Store) AppendRecord(ctx context.Context, team string, seq uint64, hash, prevHash, raw []byte) error {
	switch {
	case team == "":
		return fmt.Errorf("%w: empty team", ErrInvalid)
	case seq == 0 || seq > math.MaxInt64:
		return fmt.Errorf("%w: seq %d", ErrInvalid, seq)
	case len(hash) == 0:
		return fmt.Errorf("%w: empty hash", ErrInvalid)
	case raw == nil:
		return fmt.Errorf("%w: nil record", ErrInvalid)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		headSeq, headHash, ok, err := s.head(ctx, tx, team)
		if err != nil {
			return err
		}
		if !ok {
			headHash = nil
		}
		if seq != headSeq+1 {
			return fmt.Errorf("%w: seq %d after head %d", ErrConflict, seq, headSeq)
		}
		if !bytes.Equal(prevHash, headHash) {
			return fmt.Errorf("%w: prev hash does not match head %d", ErrConflict, headSeq)
		}
		if prevHash == nil {
			prevHash = []byte{}
		}
		if _, err := tx.ExecContext(ctx,
			s.Rebind(`INSERT INTO records (team, seq, hash, prev_hash, raw) VALUES (?, ?, ?, ?, ?)`),
			team, int64(seq), hash, prevHash, raw); err != nil {
			if IsUniqueViolation(err) {
				// Another appender took seq between our read and write.
				return fmt.Errorf("%w: seq %d was taken", ErrConflict, seq)
			}
			return fmt.Errorf("insert record: %w", err)
		}
		return nil
	})
}

// Records returns team's records with seq greater than afterSeq, in order,
// at most limit of them, or all of them if limit <= 0.
func (s *Store) Records(ctx context.Context, team string, afterSeq uint64, limit int) ([]Record, error) {
	if afterSeq > math.MaxInt64 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		s.Rebind(`SELECT seq, hash, prev_hash, raw FROM records
		 WHERE team = ? AND seq > ? ORDER BY seq LIMIT ?`),
		team, int64(afterSeq), s.limit(limit))
	if err != nil {
		return nil, fmt.Errorf("query records: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Record
	for rows.Next() {
		r := Record{Team: team}
		var seq int64
		if err := rows.Scan(&seq, &r.Hash, &r.PrevHash, &r.Raw); err != nil {
			return nil, fmt.Errorf("scan record: %w", err)
		}
		r.Seq = uint64(seq)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read records: %w", err)
	}
	return out, nil
}

// Head returns the seq and hash of team's last record; ok is false when
// the team has none.
func (s *Store) Head(ctx context.Context, team string) (seq uint64, hash []byte, ok bool, err error) {
	return s.head(ctx, s.db, team)
}

// DeleteTeam removes everything the store holds for team except its
// audit entries: its records, envelopes, invites and enrollments, in one
// transaction. The audit stays, as the record of who deleted it.
func (s *Store) DeleteTeam(ctx context.Context, team string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, table := range []string{"records", "envelopes", "invites", "enrollments"} {
			if _, err := tx.ExecContext(ctx, s.Rebind(`DELETE FROM `+table+` WHERE team = ?`), team); err != nil {
				return fmt.Errorf("delete %s: %w", table, err)
			}
		}
		return nil
	})
}

// Teams lists the teams that have at least one record, sorted.
func (s *Store) Teams(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT team FROM records ORDER BY team`)
	if err != nil {
		return nil, fmt.Errorf("query teams: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("scan team: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read teams: %w", err)
	}
	return out, nil
}

// querier is what *sql.DB and *sql.Tx share.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// head is [Store.Head] through q, so AppendRecord can read the head in
// its own transaction.
func (s *Store) head(ctx context.Context, q querier, team string) (uint64, []byte, bool, error) {
	var seq int64
	var hash []byte
	err := q.QueryRowContext(ctx,
		s.Rebind(`SELECT seq, hash FROM records WHERE team = ? ORDER BY seq DESC LIMIT 1`), team).
		Scan(&seq, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, false, nil
	}
	if err != nil {
		return 0, nil, false, fmt.Errorf("query head: %w", err)
	}
	return uint64(seq), hash, true, nil
}
