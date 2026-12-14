package controller

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/statefile"
)

func stateController(t *testing.T, saved string) (*Controller, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, ".displacer", "state.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if saved != "" {
		if err := os.WriteFile(path, []byte(saved), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := testProject("api", "db")
	p.Dir = dir
	return New(Deps{Project: p, Nodes: fakeNodes{local: "laptop", paired: []string{"devbox"}}, Remote: "devbox"}), path
}

func TestSaveState_FileWithoutVersion_RewrittenWithOne(t *testing.T) {
	t.Parallel()
	c, path := stateController(t, `{"placement":{"api":"devbox","db":"laptop"}}`)
	if err := c.loadState(); err != nil {
		t.Fatal(err)
	}
	if got := c.placementOf("api"); got != "devbox" {
		t.Fatalf("api on %q", got)
	}
	if err := c.saveState(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"version": 1`) || !strings.Contains(string(b), `"devbox"`) {
		t.Fatalf("saved %s", b)
	}
}

func TestLoadState_NewerFormat_RefusesAndLeavesTheFile(t *testing.T) {
	t.Parallel()
	newer := `{"version": 4, "placement": {"api": "devbox"}, "somethingNew": [1]}`
	c, path := stateController(t, newer)
	var tn *statefile.TooNewError
	if err := c.loadState(); !errors.As(err, &tn) {
		t.Fatalf("loadState err = %v", err)
	}
	if err := c.saveState(); !errors.As(err, &tn) {
		t.Fatalf("saveState err = %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != newer {
		t.Fatalf("file changed: %s", b)
	}
}
