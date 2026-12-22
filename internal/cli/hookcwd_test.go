package cli

import (
	"os"
	"testing"
)

func TestHookCWD_Input_DirectoryOrNothing(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`{"hook_event_name":"SessionStart","cwd":"/repo/wt"}`: "/repo/wt",
		`{"source":"startup"}`:                                "",
		"not json":                                            "",
		"":                                                    "",
	} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.WriteString(in)
		_ = w.Close()
		if got := hookCWD(r); got != want {
			t.Errorf("hookCWD(%q) = %q, want %q", in, got, want)
		}
		_ = r.Close()
	}
	r, w, err := os.Pipe() // left open: given up on, not waited for
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	if got := hookCWD(r); got != "" {
		t.Errorf("an open pipe gave %q", got)
	}
}
