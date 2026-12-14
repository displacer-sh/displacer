package teamlog

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/trust"
)

// futureChain is a team, a policy, a record of a kind this build doesn't
// know (as a later build would write it), and a policy after that.
func futureChain(t *testing.T) ([]trust.Record, trust.Key) {
	t.Helper()
	root, err := trust.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var out []trust.Record
	add := func(kind string, body any) {
		seq, prev := uint64(len(out)+1), ""
		if len(out) > 0 {
			prev = out[len(out)-1].Hash()
		}
		r, err := trust.Sign(root, "team-1", seq, prev, kind, body, at)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	add(trust.KindTeam, trust.TeamBody{Name: "Acme", Root: root.Public()})
	add(trust.KindPolicy, trust.PolicyBody{Document: "a"})
	add("grant.v2", json.RawMessage(`{"who":"everyone"}`))
	add(trust.KindPolicy, trust.PolicyBody{Document: "b"})
	return out, root
}

// TestAdd_RecordFromLaterBuild_StopsThereAndSaysSo checks that the log
// keeps refusing that record and the one after it, and that nothing past
// the prefix reaches the file.
func TestAdd_RecordFromLaterBuild_StopsThereAndSaysSo(t *testing.T) {
	t.Parallel()
	recs, _ := futureChain(t)
	path := filepath.Join(t.TempDir(), "log.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	added, err := l.Add(recs)
	if !errors.Is(err, trust.ErrUpdate) {
		t.Fatalf("Add = %v, want ErrUpdate", err)
	}
	if len(added) != 2 {
		t.Errorf("added %d, want the 2 before the record", len(added))
	}
	var ue *trust.UpdateError
	if b := l.Blocked(); !errors.As(b, &ue) || ue.Seq != 3 {
		t.Fatalf("Blocked = %v, want record 3", b)
	}
	if _, err := l.Add(recs[2:]); !errors.Is(err, trust.ErrUpdate) {
		t.Errorf("Add again = %v, want ErrUpdate", err)
	}
	if _, err := l.Add(recs[3:]); !errors.Is(err, ErrGap) {
		t.Errorf("Add past it = %v, want ErrGap", err)
	}
	if head, _ := l.Head(); head != 2 {
		t.Errorf("head %d, want 2", head)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if head, _ := again.Head(); head != 2 || again.Blocked() != nil {
		t.Errorf("reopened: head %d, blocked %v", head, again.Blocked())
	}
}

// TestOpen_FileWithRecordFromLaterBuild_ReadsPrefixAndWritesNothing checks
// that a good record following the prefix is refused, since it would be a
// second record at that seq in the file, and that records past the stop
// report ErrUpdate rather than asking for a sync that can't help.
func TestOpen_FileWithRecordFromLaterBuild_ReadsPrefixAndWritesNothing(t *testing.T) {
	t.Parallel()
	recs, root := futureChain(t)
	path := filepath.Join(t.TempDir(), "log.jsonl")
	for _, r := range recs {
		if err := trust.AppendLog(path, r); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	l, err := Open(path)
	if err != nil {
		t.Fatalf("Open = %v, want the records before the stop", err)
	}
	if head, _ := l.Head(); head != 2 || len(l.Since(0, 0)) != 2 {
		t.Fatalf("head %d", head)
	}
	if b := l.Blocked(); !errors.Is(b, trust.ErrUpdate) {
		t.Fatalf("Blocked = %v, want ErrUpdate", b)
	}
	alt, err := trust.Sign(root, "team-1", 3, recs[1].Hash(), trust.KindPolicy, trust.PolicyBody{Document: "c"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add([]trust.Record{alt}); !errors.Is(err, trust.ErrUpdate) {
		t.Errorf("Add = %v, want ErrUpdate", err)
	}
	if err := l.Append(alt); !errors.Is(err, trust.ErrUpdate) {
		t.Errorf("Append = %v, want ErrUpdate", err)
	}
	if _, err := l.Add(recs[3:]); !errors.Is(err, trust.ErrUpdate) {
		t.Errorf("Add past the stop = %v, want ErrUpdate", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("the file changed")
	}
}
