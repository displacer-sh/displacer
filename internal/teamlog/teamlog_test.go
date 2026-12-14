package teamlog

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/trust"
)

// chain makes a team and n policy records after it, signed by its root.
func chain(t *testing.T, n int) []trust.Record {
	t.Helper()
	root, err := trust.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	team, err := trust.NewID()
	if err != nil {
		t.Fatal(err)
	}
	st := trust.NewState()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var out []trust.Record
	add := func(kind string, body any) {
		_, prev := st.Head()
		r, err := trust.Sign(root, team, st.Next(), prev, kind, body, at)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Apply(r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	add(trust.KindTeam, trust.TeamBody{Name: "Acme", Root: root.Public()})
	for i := range n {
		add(trust.KindPolicy, trust.PolicyBody{Document: "grants: [] # " + string(rune('a'+i)) + "\n"})
	}
	return out
}

func TestAdd_Batches_AddsNewSkipsKnown(t *testing.T) {
	t.Parallel()
	recs := chain(t, 4)
	other := chain(t, 1)
	tests := []struct {
		name    string
		have    []trust.Record
		add     []trust.Record
		added   int
		head    uint64
		wantErr error
	}{
		{name: "all into empty", add: recs, added: 5, head: 5},
		{name: "overlap skipped", have: recs[:3], add: recs[1:], added: 2, head: 5},
		{name: "nothing new", have: recs, add: recs[2:4], head: 5},
		{name: "gap", have: recs[:2], add: recs[3:], head: 2, wantErr: ErrGap},
		{name: "other team", have: recs[:2], add: other[1:], head: 2, wantErr: ErrOtherTeam},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l, err := Open(filepath.Join(t.TempDir(), "log.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := l.Add(tt.have); err != nil {
				t.Fatal(err)
			}
			added, err := l.Add(tt.add)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if len(added) != tt.added {
				t.Errorf("added %d, want %d", len(added), tt.added)
			}
			if head, _ := l.Head(); head != tt.head {
				t.Errorf("head %d, want %d", head, tt.head)
			}
		})
	}
}

// TestAdd_Fork_Refused offers a different record at a seq the log has.
func TestAdd_Fork_Refused(t *testing.T) {
	t.Parallel()
	a, b := chain(t, 1), chain(t, 1)
	l, err := Open(filepath.Join(t.TempDir(), "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(a); err != nil {
		t.Fatal(err)
	}
	b[0].Team = a[0].Team
	if _, err := l.Add(b[:1]); err == nil {
		t.Error("a different record at seq 1 was taken")
	}
}

func TestOpen_AfterAdd_SameHeadAndRecords(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "log.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := l.Changed()
	if _, err := l.Add(chain(t, 3)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Error("Changed not closed after Add")
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h1, x1 := l.Head()
	if h2, x2 := again.Head(); h1 != h2 || x1 != x2 || again.Team() != l.Team() {
		t.Errorf("reopened head %d %s, want %d %s", h2, x2, h1, x1)
	}
	if got := again.Since(2, 1); len(got) != 1 || got[0].Seq != 3 {
		t.Errorf("Since(2, 1) = %v", got)
	}
}
