package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProjectFor_NestedInstances_DeepestWins(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	base, wt := filepath.Join(root, "app"), filepath.Join(root, "app", ".worktrees", "feat")
	for _, d := range []string{base, filepath.Join(wt, "web")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ps := []ProjectInfo{{Name: "app", Dir: base}, {Name: "app.feat", Dir: wt}}
	cases := map[string]string{
		base:                     "app",
		filepath.Join(wt, "web"): "app.feat",
		wt:                       "app.feat",
		root:                     "",
		base + "x":               "",
		"":                       "",
	}
	for dir, want := range cases {
		if got := ProjectFor(dir, ps); got != want {
			t.Errorf("ProjectFor(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestCodingBook_AddRemove_ListsInOrder(t *testing.T) {
	t.Parallel()
	var b codingBook
	a := b.add(CodingAgent{Client: "claude-code"})
	c := b.add(CodingAgent{Client: "codex"})
	if l := b.list(); len(l) != 2 || l[0].ID != a.ID || l[1].ID != c.ID || l[0].Since.IsZero() {
		t.Fatalf("list = %+v", l)
	}
	b.remove(a.ID)
	if l := b.list(); len(l) != 1 || l[0].Client != "codex" {
		t.Fatalf("after remove: %+v", l)
	}
}
