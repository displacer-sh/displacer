package controlstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/controlstore/storetest"
)

func hashOf(team string, seq uint64) []byte {
	h := sha256.Sum256(fmt.Appendf(nil, "%s/%d", team, seq))
	return h[:]
}

func mustAppend(t *testing.T, s *Store, team string, seq uint64, prev []byte) {
	t.Helper()
	raw := fmt.Appendf(nil, "record %s %d", team, seq)
	if err := s.AppendRecord(context.Background(), team, seq, hashOf(team, seq), prev, raw); err != nil {
		t.Fatalf("append %s/%d: %v", team, seq, err)
	}
}

func TestAppendRecord_AgainstHead_ChainRulesHold(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		tests := []struct {
			name    string
			team    string
			seq     uint64
			prev    []byte
			wantErr error
		}{
			{"next", "a", 3, hashOf("a", 2), nil},
			{"gap", "a", 4, hashOf("a", 2), ErrConflict},
			{"duplicate seq", "a", 2, hashOf("a", 1), ErrConflict},
			{"behind", "a", 1, nil, ErrConflict},
			{"wrong prev", "a", 3, hashOf("a", 1), ErrConflict},
			{"empty prev", "a", 3, nil, ErrConflict},
			{"other team's prev", "a", 3, hashOf("b", 1), ErrConflict},
			{"other team starts at 2", "b", 2, hashOf("a", 2), ErrConflict},
			{"other team genesis", "b", 1, nil, nil},
			{"genesis with prev", "c", 1, hashOf("a", 2), ErrConflict},
			{"zero seq", "c", 0, nil, ErrInvalid},
			{"empty team", "", 1, nil, ErrInvalid},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				s, _ := openTest(t, b)
				mustAppend(t, s, "a", 1, nil)
				mustAppend(t, s, "a", 2, hashOf("a", 1))
				err := s.AppendRecord(context.Background(), tt.team, tt.seq, hashOf(tt.team, tt.seq), tt.prev, []byte("r"))
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("err = %v, want %v", err, tt.wantErr)
				}
			})
		}
	})
}

func TestAppendRecord_Concurrent_ExactlyOneWins(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		mustAppend(t, s, "a", 1, nil)
		const n = 16
		var wg sync.WaitGroup
		errs := make([]error, n)
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				hash := sha256.Sum256(fmt.Appendf(nil, "writer %d", i))
				errs[i] = s.AppendRecord(context.Background(), "a", 2, hash[:], hashOf("a", 1), []byte{byte(i)})
			}()
		}
		wg.Wait()
		wins := 0
		for _, err := range errs {
			switch {
			case err == nil:
				wins++
			case !errors.Is(err, ErrConflict):
				t.Errorf("loser got %v, want ErrConflict", err)
			}
		}
		if wins != 1 {
			t.Errorf("%d appends won, want 1", wins)
		}
		if seq, _, _, _ := s.Head(context.Background(), "a"); seq != 2 {
			t.Errorf("head = %d", seq)
		}
	})
}

func TestRecords_AfterSeqAndLimit_InOrder(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		ctx := context.Background()
		var prev []byte
		for i := uint64(1); i <= 5; i++ {
			mustAppend(t, s, "a", i, prev)
			prev = hashOf("a", i)
		}
		mustAppend(t, s, "b", 1, nil)

		tests := []struct {
			after    uint64
			limit    int
			wantSeqs []uint64
		}{
			{0, 0, []uint64{1, 2, 3, 4, 5}},
			{2, 0, []uint64{3, 4, 5}},
			{2, 2, []uint64{3, 4}},
			{5, 0, nil},
			{99, 0, nil},
		}
		for _, tt := range tests {
			got, err := s.Records(ctx, "a", tt.after, tt.limit)
			if err != nil {
				t.Fatal(err)
			}
			var seqs []uint64
			for _, r := range got {
				seqs = append(seqs, r.Seq)
				if r.Team != "a" || !bytes.Equal(r.Hash, hashOf("a", r.Seq)) {
					t.Errorf("record %d: %+v", r.Seq, r)
				}
			}
			if fmt.Sprint(seqs) != fmt.Sprint(tt.wantSeqs) {
				t.Errorf("Records(after %d, limit %d) = %v, want %v", tt.after, tt.limit, seqs, tt.wantSeqs)
			}
		}
		got, _ := s.Records(ctx, "a", 2, 1)
		if !bytes.Equal(got[0].PrevHash, hashOf("a", 2)) || string(got[0].Raw) != "record a 3" {
			t.Errorf("record 3 = %+v", got[0])
		}
	})
}

func TestHead_EmptyThenFilled_ReportsLast(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		ctx := context.Background()
		if _, _, ok, err := s.Head(ctx, "a"); ok || err != nil {
			t.Errorf("empty head ok=%v err=%v", ok, err)
		}
		mustAppend(t, s, "a", 1, nil)
		seq, hash, ok, err := s.Head(ctx, "a")
		if err != nil || !ok || seq != 1 || !bytes.Equal(hash, hashOf("a", 1)) {
			t.Errorf("head = %d %x %v %v", seq, hash, ok, err)
		}
	})
}

func TestTeams_Several_Sorted(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		if got, _ := s.Teams(context.Background()); len(got) != 0 {
			t.Errorf("teams = %v", got)
		}
		mustAppend(t, s, "zeta", 1, nil)
		mustAppend(t, s, "alpha", 1, nil)
		mustAppend(t, s, "alpha", 2, hashOf("alpha", 1))
		got, err := s.Teams(context.Background())
		if err != nil || fmt.Sprint(got) != "[alpha zeta]" {
			t.Errorf("teams = %v, %v", got, err)
		}
	})
}

func TestDeleteTeam_OneTeam_OthersAndAuditKept(t *testing.T) {
	t.Parallel()
	eachBackend(t, func(t *testing.T, b storetest.Backend) {
		s, _ := openTest(t, b)
		ctx := context.Background()
		for _, team := range []string{"gone", "kept"} {
			mustAppend(t, s, team, 1, nil)
			if err := s.PutEnvelope(ctx, team, "dev", 1, []byte(`{}`)); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Audit(ctx, Entry{Team: team, Actor: "alice", Action: "env.put"}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.DeleteTeam(ctx, "gone"); err != nil {
			t.Fatal(err)
		}
		if got, _ := s.Teams(ctx); fmt.Sprint(got) != "[kept]" {
			t.Errorf("teams = %v", got)
		}
		if _, err := s.Envelope(ctx, "gone", "dev"); !errors.Is(err, ErrNotFound) {
			t.Errorf("gone's envelope: %v", err)
		}
		if _, err := s.Envelope(ctx, "kept", "dev"); err != nil {
			t.Errorf("kept's envelope: %v", err)
		}
		if es, err := s.AuditSince(ctx, "gone", time.Time{}, 0); err != nil || len(es) != 1 {
			t.Errorf("gone's audit = %v, %v", es, err)
		}
	})
}
