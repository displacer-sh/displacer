package cli

import (
	"io"
	"log/slog"
	"slices"
	"testing"
)

func TestReachedNames_Add_NewestFirstCappedAndKept(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := openReachedNames(dir, log)
	for _, n := range []string{"a.local", "b.local", "a.local", "c.local", "d.local"} {
		r.add(n)
	}
	want := []string{"d.local", "c.local", "a.local"}
	if got := r.list(); !slices.Equal(got, want) {
		t.Fatalf("list = %q, want %q", got, want)
	}
	if got := openReachedNames(dir, log).list(); !slices.Equal(got, want) {
		t.Errorf("after reopening, list = %q, want %q", got, want)
	}
}
