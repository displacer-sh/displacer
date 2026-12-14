package instance

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// git is what rev-parse says about a directory's repository: its git
// directory, the common directory its worktrees share, the worktree's top
// and the branch checked out there ("" when HEAD is detached). gitDir and
// commonDir are equal in the main worktree.
type git struct {
	gitDir, commonDir, top, branch string
}

// gitInfo runs git rev-parse in dir. It fails when dir isn't in a git
// repository.
func gitInfo(dir string) (git, error) {
	out, err := runGit(dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel")
	if err != nil {
		return git{}, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		return git{}, fmt.Errorf("unexpected git output %q", out)
	}
	g := git{gitDir: realpath(lines[0]), commonDir: realpath(lines[1]), top: realpath(lines[2])}
	if b, err := runGit(dir, "branch", "--show-current"); err == nil {
		g.branch = strings.TrimSpace(b)
	}
	return g, nil
}

// runGit runs git in dir and returns its stdout. GIT_OPTIONAL_LOCKS=0
// keeps these read-only queries from taking the index lock, so they never
// get in the way of the user's own git commands.
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	return string(out), err
}

// realpath is p with symlinks resolved, or p itself if that fails.
func realpath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// worktree is one entry of `git worktree list --porcelain`.
type worktree struct {
	path, branch string
}

// linkedWorktrees parses `git worktree list --porcelain` into the linked
// worktrees other than main. A bare entry and one git reports as prunable
// (its directory is gone) are left out. A locked one is kept.
func linkedWorktrees(porcelain, main string) []worktree {
	var out []worktree
	for _, block := range strings.Split(strings.TrimSpace(porcelain), "\n\n") {
		var w worktree
		skip := false
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "worktree "):
				w.path = realpath(strings.TrimPrefix(line, "worktree "))
			case strings.HasPrefix(line, "branch "):
				w.branch = strings.TrimPrefix(strings.TrimPrefix(line, "branch "), "refs/heads/")
			case line == "bare" || strings.HasPrefix(line, "prunable"):
				skip = true
			}
		}
		if w.path == "" || skip || w.path == main {
			continue
		}
		out = append(out, w)
	}
	return out
}
