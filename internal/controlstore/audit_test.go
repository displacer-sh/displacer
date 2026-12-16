package controlstore

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"displacer.sh/displacer/internal/controlstore/storetest"
)

func TestAudit_Entry_Validated(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		tests := []struct {
			name    string
			entry   Entry
			wantErr error
		}{
			{"full", Entry{Team: "t", Actor: "a", Action: "exec", Detail: json.RawMessage(`{"c":"api"}`)}, nil},
			{"no detail", Entry{Team: "t", Action: "exec"}, nil},
			{"bad detail", Entry{Team: "t", Action: "exec", Detail: json.RawMessage(`{`)}, ErrInvalid},
			{"no team", Entry{Action: "exec"}, ErrInvalid},
			{"no action", Entry{Team: "t"}, ErrInvalid},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				s, _ := openTest(t, b)
				if _, err := s.Audit(context.Background(), tt.entry); !errors.Is(err, tt.wantErr) {
					t.Errorf("err = %v, want %v", err, tt.wantErr)
				}
			})
		}
	})
}

// TestAuditSince_SinceLimitTeam_OrderedByTime adds entries out of time
// order, two of them at the same time, and one for another team.
func TestAuditSince_SinceLimitTeam_OrderedByTime(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		ctx := context.Background()
		t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		for _, e := range []Entry{
			{Team: "t", Time: t0.Add(3 * time.Minute), Action: "d"},
			{Team: "t", Time: t0.Add(1 * time.Minute), Action: "b"},
			{Team: "t", Time: t0, Action: "a"},
			{Team: "u", Time: t0.Add(2 * time.Minute), Action: "other"},
			{Team: "t", Time: t0.Add(1 * time.Minute), Action: "c", Detail: json.RawMessage(`{"x":1}`)},
		} {
			if _, err := s.Audit(ctx, e); err != nil {
				t.Fatal(err)
			}
		}
		tests := []struct {
			since time.Time
			limit int
			want  string
		}{
			{time.Time{}, 0, "abcd"},
			{t0.Add(time.Minute), 0, "bcd"},
			{t0, 2, "ab"},
			{t0.Add(time.Hour), 0, ""},
		}
		for _, tt := range tests {
			got, err := s.AuditSince(ctx, "t", tt.since, tt.limit)
			if err != nil {
				t.Fatal(err)
			}
			var actions string
			for _, e := range got {
				actions += e.Action
			}
			if actions != tt.want {
				t.Errorf("AuditSince(%v, %d) = %q, want %q", tt.since, tt.limit, actions, tt.want)
			}
		}
		got, _ := s.AuditSince(ctx, "t", t0.Add(time.Minute), 2)
		if string(got[1].Detail) != `{"x":1}` || got[0].Detail != nil || !got[1].Time.Equal(t0.Add(time.Minute)) {
			t.Errorf("entries = %+v", got)
		}
	})
}

func TestPruneAudit_BeforeOnly_TeamOnly(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		ctx := context.Background()
		t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		for i, team := range []string{"t", "t", "t", "u"} {
			if _, err := s.Audit(ctx, Entry{Team: team, Time: t0.Add(time.Duration(i) * time.Hour), Action: "x"}); err != nil {
				t.Fatal(err)
			}
		}
		n, err := s.PruneAudit(ctx, "t", t0.Add(2*time.Hour))
		if err != nil || n != 2 {
			t.Fatalf("pruned %d, %v", n, err)
		}
		if got, _ := s.AuditSince(ctx, "t", time.Time{}, 0); len(got) != 1 {
			t.Errorf("t left = %d", len(got))
		}
		if got, _ := s.AuditSince(ctx, "u", time.Time{}, 0); len(got) != 1 {
			t.Errorf("u left = %d", len(got))
		}
	})
}
