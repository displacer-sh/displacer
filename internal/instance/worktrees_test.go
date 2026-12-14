package instance

import (
	"reflect"
	"testing"
)

func TestParseWorktrees_Porcelain_LinkedInstanceNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"main only", "worktree /r\nHEAD abc\nbranch refs/heads/main\n", []string{}},
		{"branches", "worktree /r\nbranch refs/heads/main\n\nworktree /w/a\nHEAD 1\nbranch refs/heads/feat/Login\n\nworktree /w/b\nbranch refs/heads/fix-2\n",
			[]string{"feat-login", "fix-2"}},
		{"detached uses the directory", "worktree /r\n\nworktree /w/scratch\nHEAD 1\ndetached\n", []string{"scratch"}},
		{"branch named base", "worktree /r\n\nworktree /w/x\nbranch refs/heads/base\n", []string{"wt-x"}},
		{"prunable is gone", "worktree /r\n\nworktree /w/gone\nbranch refs/heads/old\nprunable gitdir file points to non-existent location\n", []string{}},
		{"locked is kept", "worktree /r\n\nworktree /w/usb\nbranch refs/heads/away\nlocked\n", []string{"away"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseWorktrees(tt.in, "/r"); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestWorktreeInstances_OutsideGit_Error(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if got, err := WorktreeInstances(dir + "/compose.yaml"); err == nil {
		t.Errorf("got %q and no error, want an error: an unreadable list must not read as no worktrees", got)
	}
}
