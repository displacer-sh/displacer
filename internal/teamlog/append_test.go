package teamlog

import (
	"path/filepath"
	"testing"

	"displacer.sh/displacer/internal/trust"
)

func openWith(t *testing.T, recs []trust.Record) *Log {
	t.Helper()
	l, err := Open(filepath.Join(t.TempDir(), "log.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(recs); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestAppend_NextRecord_WrittenAndNotified(t *testing.T) {
	t.Parallel()
	recs := chain(t, 2)
	l := openWith(t, recs[:2])
	changed := l.Changed()
	if err := l.Append(recs[2]); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Error("Changed not closed after Append")
	}
	if head, _ := l.Head(); head != 3 {
		t.Errorf("head %d, want 3", head)
	}
}

func TestAppend_RecordOutOfOrder_RefusedNothingNotified(t *testing.T) {
	t.Parallel()
	recs := chain(t, 2)
	l := openWith(t, recs[:1])
	changed := l.Changed()
	if err := l.Append(recs[2]); err == nil {
		t.Fatal("Append took a record past the head")
	}
	select {
	case <-changed:
		t.Error("Changed closed after a refused Append")
	default:
	}
	if head, _ := l.Head(); head != 1 {
		t.Errorf("head %d, want 1", head)
	}
}

func TestState_AfterAdd_CopyUnaffected(t *testing.T) {
	t.Parallel()
	recs := chain(t, 2)
	l := openWith(t, recs[:2])
	st := l.State()
	if _, err := l.Add(recs[2:]); err != nil {
		t.Fatal(err)
	}
	if seq, _ := st.Head(); seq != 2 {
		t.Errorf("copy's head moved to %d", seq)
	}
	var live uint64
	l.View(func(st *trust.State) { live, _ = st.Head() })
	if live != 3 {
		t.Errorf("View head %d, want 3", live)
	}
}

func TestSince_Bounds_Expected(t *testing.T) {
	t.Parallel()
	l := openWith(t, chain(t, 4))
	tests := []struct {
		name      string
		after     uint64
		limit     int
		wantFirst uint64
		wantCount int
	}{
		{name: "all", after: 0, limit: 0, wantFirst: 1, wantCount: 5},
		{name: "after head", after: 5, limit: 0, wantCount: 0},
		{name: "past head", after: 9, limit: 0, wantCount: 0},
		{name: "limited", after: 1, limit: 2, wantFirst: 2, wantCount: 2},
		{name: "negative limit means all", after: 3, limit: -1, wantFirst: 4, wantCount: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := l.Since(tt.after, tt.limit)
			if len(got) != tt.wantCount {
				t.Fatalf("got %d records, want %d", len(got), tt.wantCount)
			}
			if len(got) > 0 && got[0].Seq != tt.wantFirst {
				t.Errorf("first seq %d, want %d", got[0].Seq, tt.wantFirst)
			}
		})
	}
}
