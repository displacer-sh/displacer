package agentlog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFile_Restart_RecordsReadBack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := Open(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		s.Add(rec(i, "INFO"))
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// A write cut short by a crash leaves half a line.
	f, _ := os.OpenFile(filepath.Join(dir, fileName), os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString(`{"time":"2026-12-`)
	_ = f.Close()

	s, err = Open(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if got := msgs(s.Read(Query{})); got != "m0,m1,m2" {
		t.Fatalf("read back %s", got)
	}
}

func TestFile_SizeCap_Rotated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const max = 2000
	s, err := Open(Options{Dir: dir, FileMax: max})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		r := rec(i, "INFO")
		r.Msg = strings.Repeat("x", 50)
		s.Add(r)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{fileName, oldName} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if st.Size() > max {
			t.Fatalf("%s is %d bytes, over %d", name, st.Size(), max)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", name, st.Mode())
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("%d files, want 2", len(entries))
	}
}

func TestFile_AddAfterClose_MemoryOnly(t *testing.T) {
	t.Parallel()
	s, _ := Open(Options{Dir: t.TempDir()})
	_ = s.Close()
	s.Add(rec(0, "INFO")) // no panic on the closed queue
	if len(s.Read(Query{})) != 1 {
		t.Fatal("not kept in memory")
	}
}
