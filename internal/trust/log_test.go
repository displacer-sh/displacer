package trust

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadLog_FullTeam_RoundTrips(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	path := filepath.Join(t.TempDir(), "team", "log.jsonl")
	for _, r := range f.recs {
		if err := AppendLog(path, r); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("log mode = %04o, want 0600", info.Mode().Perm())
	}

	s, recs, err := LoadLog(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != len(f.recs) {
		t.Fatalf("loaded %d records, want %d", len(recs), len(f.recs))
	}
	gotSeq, gotHash := s.Head()
	wantSeq, wantHash := f.s.Head()
	if gotSeq != wantSeq || gotHash != wantHash {
		t.Fatalf("head = %d %s, want %d %s", gotSeq, gotHash, wantSeq, wantHash)
	}
	if s.TeamName() != "Acme" || len(s.People()) != 2 || len(s.Devices()) != 2 || len(s.Machines()) != 1 || len(s.Envs()) != 1 {
		t.Fatalf("reloaded state is missing things: %d people, %d devices, %d machines, %d envs",
			len(s.People()), len(s.Devices()), len(s.Machines()), len(s.Envs()))
	}
	if string(s.Policy()) != "grants: []\n" || !s.IsAdminKey(f.admin.ID()) || !s.IsControlKey(f.ctl.ID()) {
		t.Fatal("reloaded state lost the policy, admin or control key")
	}
	if _, ok := s.DeviceByTLS(fp("mem-dev")); !ok {
		t.Fatal("device not found by TLS after reload")
	}
	if _, ok := s.MachineByTLS(fp("devbox")); !ok {
		t.Fatal("machine not found by TLS after reload")
	}
	if _, ok := s.RecipientKey(f.mach.ID()); !ok {
		t.Fatal("machine is not a recipient after reload")
	}
}

func TestLoadLog_Missing_Empty(t *testing.T) {
	t.Parallel()
	s, recs, err := LoadLog(filepath.Join(t.TempDir(), "none.jsonl"))
	if err != nil || !s.Empty() || recs != nil {
		t.Fatalf("LoadLog(missing) = %v, %v, %v", s.Empty(), recs, err)
	}
}

func TestLoadLog_Damaged_ErrorNamesSeq(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		damage func(lines [][]byte) [][]byte
		want   string
	}{
		{"tampered body", func(lines [][]byte) [][]byte {
			lines[4] = bytes.Replace(lines[4], []byte("Mel"), []byte("Eve"), 1)
			return lines
		}, "seq 5"},
		{"dropped record", func(lines [][]byte) [][]byte {
			return append(lines[:3:3], lines[4:]...)
		}, "seq 5"},
		{"cut short before the last line", func(lines [][]byte) [][]byte {
			lines[3] = append(lines[3][:len(lines[3])-6], '\n')
			return lines
		}, "line 4"},
		{"unknown field", func(lines [][]byte) [][]byte {
			lines[2] = bytes.Replace(lines[2], []byte(`{"team"`), []byte(`{"x":1,"team"`), 1)
			return lines
		}, "line 3"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			var lines [][]byte
			for _, r := range f.recs {
				b, _ := json.Marshal(r)
				lines = append(lines, append(b, '\n'))
			}
			path := filepath.Join(t.TempDir(), "log.jsonl")
			if err := os.WriteFile(path, bytes.Join(c.damage(lines), nil), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, err := LoadLog(path)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("LoadLog = %v, want an error mentioning %q", err, c.want)
			}
		})
	}
}
