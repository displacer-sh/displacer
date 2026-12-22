package instance

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInCheckout_ProjectInWorktree_SamePathThere(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := realpath(t.TempDir())
	main, other := filepath.Join(root, "repo"), filepath.Join(root, "other")
	wt := filepath.Join(main, ".claude", "worktrees", "feat")
	for _, d := range []string{filepath.Join(main, "app"), filepath.Join(main, "docs"), other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "f"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"-C", other, "init", "-q"}, {"-C", main, "init", "-q"}, {"-C", main, "add", "."},
		{"-C", main, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init"},
		{"-C", main, "worktree", "add", "-q", "-b", "feat", wt},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	tests := []struct{ name, project, dir, want string }{
		{"nothing given", main, "", main},
		{"the worktree's top", filepath.Join(main, "app"), wt, filepath.Join(wt, "app")},
		{"elsewhere in the worktree", filepath.Join(main, "app"), filepath.Join(wt, "docs"), filepath.Join(wt, "app")},
		{"a project at the top", main, filepath.Join(wt, "docs"), wt},
		{"the same checkout", filepath.Join(main, "app"), filepath.Join(main, "docs"), filepath.Join(main, "app")},
		{"another repository", main, other, other},
		{"no repository", main, root, root},
	}
	for _, tt := range tests {
		if got := InCheckout(tt.project, tt.dir); got != tt.want {
			t.Errorf("%s: InCheckout(%q, %q) = %q, want %q", tt.name, tt.project, tt.dir, got, tt.want)
		}
	}
}
