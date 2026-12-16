package controlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Entry is one line of a team's audit log.
type Entry struct {
	// ID is assigned by [Store.Audit] and ignored when adding.
	ID int64
	// Team is the team whose log it's in. It's required.
	Team string
	// Time is when it happened. Zero means now when adding.
	Time time.Time
	// Actor is who did it, as the control plane names them.
	Actor string
	// Action is what happened, such as "record" or "refused". It's
	// required.
	Action string
	// Detail is any JSON, or empty. It must never hold secret values.
	Detail json.RawMessage
}

// Audit appends an entry and returns its ID. A zero Time means now, on
// the system clock.
func (s *Store) Audit(ctx context.Context, e Entry) (int64, error) {
	if e.Team == "" || e.Action == "" {
		return 0, fmt.Errorf("%w: audit entry needs team and action", ErrInvalid)
	}
	var detail sql.NullString
	if len(e.Detail) > 0 {
		if !json.Valid(e.Detail) {
			return 0, fmt.Errorf("%w: audit detail is not JSON", ErrInvalid)
		}
		detail = sql.NullString{String: string(e.Detail), Valid: true}
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	var id int64
	if err := s.db.QueryRowContext(ctx,
		s.Rebind(`INSERT INTO audit (team, time, actor, action, detail) VALUES (?, ?, ?, ?, ?) RETURNING id`),
		e.Team, nanos(e.Time), e.Actor, e.Action, detail).Scan(&id); err != nil {
		return 0, fmt.Errorf("insert audit entry: %w", err)
	}
	return id, nil
}

// AuditSince returns team's entries at or after since, oldest first, with
// ties in the order they were added. It returns at most limit of them, or
// all of them if limit <= 0.
func (s *Store) AuditSince(ctx context.Context, team string, since time.Time, limit int) ([]Entry, error) {
	rows, err := s.db.QueryContext(ctx,
		s.Rebind(`SELECT id, time, actor, action, detail FROM audit
		 WHERE team = ? AND time >= ? ORDER BY time, id LIMIT ?`),
		team, nanos(since), s.limit(limit))
	if err != nil {
		return nil, fmt.Errorf("query audit: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Entry
	for rows.Next() {
		e := Entry{Team: team}
		var t int64
		var detail sql.NullString
		if err := rows.Scan(&e.ID, &t, &e.Actor, &e.Action, &detail); err != nil {
			return nil, fmt.Errorf("scan audit entry: %w", err)
		}
		e.Time = fromNanos(t)
		if detail.Valid {
			e.Detail = json.RawMessage(detail.String)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read audit: %w", err)
	}
	return out, nil
}

// PruneAudit deletes team's entries older than before and reports how many.
func (s *Store) PruneAudit(ctx context.Context, team string, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		s.Rebind(`DELETE FROM audit WHERE team = ? AND time < ?`), team, nanos(before))
	if err != nil {
		return 0, fmt.Errorf("prune audit: %w", err)
	}
	return res.RowsAffected()
}
