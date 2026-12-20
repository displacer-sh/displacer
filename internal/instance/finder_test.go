package instance

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFinder_WorktreesAddedAndRemoved_Seen(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	main := filepath.Join(root, "main")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = main
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main, "compose.yaml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-qm", "init")
	var f Finder
	base := filepath.Join(main, "compose.yaml")
	files := func() []string {
		t.Helper()
		got, err := f.OverlayFiles(base)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := files(); len(got) != 0 {
		t.Fatalf("no worktrees: got %v", got)
	}
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	git("worktree", "add", "-q", "-b", "a", a)
	git("worktree", "add", "-q", "-b", "b", b)
	want := []string{filepath.Join(realpath(a), "compose.yaml"), filepath.Join(realpath(b), "compose.yaml")}
	if got := files(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after adding two: got %v, want %v", got, want)
	}
	if err := os.RemoveAll(b); err != nil {
		t.Fatal(err)
	}
	if got := files(); !reflect.DeepEqual(got, want[:1]) {
		t.Errorf("after deleting one outside git: got %v, want %v", got, want[:1])
	}
	git("worktree", "remove", "--force", a)
	if got := files(); len(got) != 0 {
		t.Errorf("after git worktree remove: got %v", got)
	}
}
