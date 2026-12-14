package eventlog

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type ev struct {
	N   int    `json:"n"`
	Pad string `json:"pad,omitempty"`
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func open(t *testing.T, dir string, c *clock, maxAge time.Duration, maxSize int64) *Log {
	t.Helper()
	l, err := Open(Options{Dir: dir, MaxAge: maxAge, MaxSize: maxSize, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func numbers(t *testing.T, l *Log, n int) []int {
	t.Helper()
	lines, err := l.Tail(n)
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for _, line := range lines {
		var e ev
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e.N)
	}
	return out
}

func diskSize(t *testing.T, dir string) int64 {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, e := range ents {
		fi, _ := e.Info()
		total += fi.Size()
	}
	return total
}

func TestTail_AcrossReopen_KeepsHistoryInOrder(t *testing.T) {
	t.Parallel()
	dir, c := t.TempDir(), &clock{time.Unix(1_700_000_000, 0)}
	l := open(t, dir, c, 0, 0)
	for i := 1; i <= 3; i++ {
		l.Write(ev{N: i})
	}
	_ = l.Close()
	c.t = c.t.Add(time.Second)
	l = open(t, dir, c, 0, 0)
	l.Write(ev{N: 4})
	tests := []struct {
		n    int
		want string
	}{
		{0, "[]"}, {2, "[3 4]"}, {4, "[1 2 3 4]"}, {10, "[1 2 3 4]"},
	}
	for _, tt := range tests {
		if got := fmtInts(numbers(t, l, tt.n)); got != tt.want {
			t.Errorf("Tail(%d) = %s, want %s", tt.n, got, tt.want)
		}
	}
}

func TestNewest_Filtered_PagesNewestFirstAcrossSegments(t *testing.T) {
	t.Parallel()
	dir, c := t.TempDir(), &clock{time.Unix(1_700_000_000, 0)}
	l := open(t, dir, c, 0, 0)
	for i := 1; i <= 4; i++ {
		l.Write(ev{N: i})
	}
	_ = l.Close()
	c.t = c.t.Add(time.Second)
	l = open(t, dir, c, 0, 0)
	for i := 5; i <= 8; i++ {
		l.Write(ev{N: i})
	}
	odd := func(line json.RawMessage) bool {
		var e ev
		return json.Unmarshal(line, &e) == nil && e.N%2 == 1
	}
	tests := []struct {
		n        int
		want     string
		wantMore bool
	}{
		{0, "[]", false}, {2, "[7 5]", true}, {3, "[7 5 3]", true}, {4, "[7 5 3 1]", false}, {9, "[7 5 3 1]", false},
	}
	for _, tt := range tests {
		lines, more, err := l.Newest(tt.n, odd)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, line := range lines {
			var e ev
			_ = json.Unmarshal(line, &e)
			got = append(got, e.N)
		}
		if fmtInts(got) != tt.want || more != tt.wantMore {
			t.Errorf("Newest(%d) = %s, %v; want %s, %v", tt.n, fmtInts(got), more, tt.want, tt.wantMore)
		}
	}
}

func fmtInts(v []int) string {
	b, _ := json.Marshal(v)
	if v == nil {
		return "[]"
	}
	return strings.ReplaceAll(string(b), ",", " ")
}

func TestWrite_PastMaxSize_RemovesOldestAndStaysUnderCap(t *testing.T) {
	t.Parallel()
	dir, c := t.TempDir(), &clock{time.Unix(1_700_000_000, 0)}
	const maxSize = 512 << 10 // segments of 64 KiB
	l := open(t, dir, c, 0, maxSize)
	pad := strings.Repeat("x", 1000)
	for i := range 2000 { // about 2 MB
		c.t = c.t.Add(time.Millisecond)
		l.Write(ev{N: i, Pad: pad})
	}
	if got := diskSize(t, dir); got > maxSize {
		t.Errorf("log takes %d bytes, want at most %d", got, maxSize)
	}
	got := numbers(t, l, 5000)
	if len(got) == 0 || got[len(got)-1] != 1999 {
		t.Fatalf("newest event missing: %v", got[max(0, len(got)-3):])
	}
	if got[0] == 0 {
		t.Errorf("oldest event kept past the size cap")
	}
	if len(got) < 300 { // (8-1)/8 of 512 KiB holds over 350 of these
		t.Errorf("kept only %d events, want most of the cap used", len(got))
	}
}

func TestWrite_OverADay_RotatesAndAgesOut(t *testing.T) {
	t.Parallel()
	dir, c := t.TempDir(), &clock{time.Unix(1_700_000_000, 0)}
	l := open(t, dir, c, 72*time.Hour, 0)
	for day := range 10 {
		c.t = c.t.Add(24 * time.Hour)
		l.Write(ev{N: day})
		// segment mtimes are the real clock; age them as the fake one says
		segs, _ := l.segmentsLocked()
		for _, s := range segs {
			if st, err := os.Stat(s.path); err == nil && st.ModTime().After(c.t) {
				_ = os.Chtimes(s.path, c.t.Add(-24*time.Hour), c.t.Add(-24*time.Hour))
			}
		}
	}
	got := numbers(t, l, 100)
	if len(got) == 0 || got[len(got)-1] != 9 {
		t.Fatalf("newest event missing: %v", got)
	}
	if got[0] < 6 {
		t.Errorf("kept events from day %d, want only the last 3 days or so: %v", got[0], got)
	}
}

func TestTail_TornLastLine_IsSkipped(t *testing.T) {
	t.Parallel()
	dir, c := t.TempDir(), &clock{time.Unix(1_700_000_000, 0)}
	l := open(t, dir, c, 0, 0)
	l.Write(ev{N: 1})
	f, err := os.OpenFile(filepath.Join(dir, current), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"n":2,"pa`)
	_ = f.Close()
	if got := fmtInts(numbers(t, l, 10)); got != "[1]" {
		t.Errorf("Tail = %s, want [1]", got)
	}
}

func TestWrite_WithStdout_CopiesEachLine(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	l, err := Open(Options{Dir: t.TempDir(), Stdout: &out})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	l.Write(ev{N: 1})
	l.Write(ev{N: 2})
	if got, want := out.String(), "{\"n\":1}\n{\"n\":2}\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}
