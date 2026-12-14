package trust

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestLoadLog_LastLineWithoutNewline_TornIgnoredWholeKept also checks that
// the next AppendLog repairs the tail, so the record after it reads back.
func TestLoadLog_LastLineWithoutNewline_TornIgnoredWholeKept(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		cut      int // bytes cut from the end of the log, newline included
		wantRecs int // records loaded, as an offset from all of them
	}{
		{"torn last line", 20, -1},
		{"only the newline missing", 1, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			var data []byte
			for _, r := range f.recs {
				b, _ := json.Marshal(r)
				data = append(append(data, b...), '\n')
			}
			path := filepath.Join(t.TempDir(), "log.jsonl")
			if err := os.WriteFile(path, data[:len(data)-c.cut], 0o600); err != nil {
				t.Fatal(err)
			}
			s, recs, err := LoadLog(path)
			if err != nil {
				t.Fatal(err)
			}
			if want := len(f.recs) + c.wantRecs; len(recs) != want {
				t.Fatalf("loaded %d records, want %d", len(recs), want)
			}

			var next Record
			if len(recs) < len(f.recs) {
				next = f.recs[len(recs)]
			} else {
				next = f.sign(f.admin, KindPolicy, PolicyBody{Document: "next"})
			}
			if err := s.Apply(next); err != nil {
				t.Fatal(err)
			}
			if err := AppendLog(path, next); err != nil {
				t.Fatal(err)
			}
			_, recs2, err := LoadLog(path)
			if err != nil {
				t.Fatalf("LoadLog after append: %v", err)
			}
			if len(recs2) != len(recs)+1 {
				t.Fatalf("after append: %d records, want %d", len(recs2), len(recs)+1)
			}
		})
	}
}
