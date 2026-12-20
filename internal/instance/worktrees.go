package instance

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// OverlayFiles lists the compose files of the linked worktrees of the
// repository whose main worktree holds baseFile: the same path inside each
// worktree, where that file exists. A base outside git has none.
func OverlayFiles(baseFile string) ([]string, error) {
	g, err := gitInfo(filepath.Dir(baseFile))
	if err != nil || g.gitDir != g.commonDir {
		return nil, nil
	}
	rel, err := filepath.Rel(g.top, realpath(baseFile))
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil, nil
	}
	ws, err := listWorktrees(g.top)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, w := range ws {
		f := filepath.Join(w.path, rel)
		if _, err := os.Stat(f); err == nil {
			files = append(files, f)
		}
	}
	return files, nil
}

// listWorktrees runs git worktree list in a main worktree's top: its
// linked worktrees.
func listWorktrees(top string) ([]worktree, error) {
	out, err := runGit(top, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git worktree list in %s: %w", top, err)
	}
	return linkedWorktrees(out, top), nil
}

// WorktreeInstances lists the instance names of every linked worktree of
// the repository whose main worktree holds baseFile, whether or not its
// overlay is up or the compose file is there: what a worktree's data is
// kept for. A worktree git reports as prunable (its directory is gone) is
// left out. A locked one is kept. Unlike OverlayFiles it fails when the
// list can't be read, including when baseFile isn't in a git main
// worktree, so a caller never mistakes "unknown" for "none".
func WorktreeInstances(baseFile string) ([]string, error) {
	g, err := gitInfo(filepath.Dir(baseFile))
	if err != nil {
		return nil, fmt.Errorf("%s is not in a git repository: %w", baseFile, err)
	}
	if g.gitDir != g.commonDir {
		return nil, fmt.Errorf("%s is in a linked worktree, not the main one", baseFile)
	}
	out, err := runGit(g.top, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, fmt.Errorf("git worktree list in %s: %w", g.top, err)
	}
	return parseWorktrees(out, g.top), nil
}

// parseWorktrees turns `git worktree list --porcelain` into the instance
// names of the linked worktrees other than main, sorted.
func parseWorktrees(porcelain, main string) []string {
	set := map[string]bool{}
	for _, w := range linkedWorktrees(porcelain, main) {
		set[overlayName(w.branch, w.path)] = true
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
