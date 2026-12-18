package changes

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Stat is how far a worktree has moved from its base checkout, for a
// person to see at a glance: commits since the merge base, files changed
// (untracked ones too), lines added and removed in tracked files, and when
// the worktree last committed. Touched is the last sign of work in it: its
// last commit, the newest change to a changed file, or when the worktree
// was made, whichever is latest.
type Stat struct {
	Ahead      int
	Files      int
	Added      int
	Deleted    int
	LastCommit time.Time
	Touched    time.Time
}

// touchedPaths is how many changed files touched reads the times of: past
// it, a worktree is busy enough that the first ones tell.
const touchedPaths = 500

// stat works out a worktree's Stat. paths are its changed paths from mb.
func stat(ctx context.Context, top, mb string, paths []string) (Stat, error) {
	s := Stat{Files: len(paths)}
	n, err := git(ctx, top, "rev-list", "--count", mb+"..HEAD")
	if err != nil {
		return Stat{}, err
	}
	s.Ahead, _ = strconv.Atoi(strings.TrimSpace(n))
	num, err := git(ctx, top, "diff", "--numstat", mb)
	if err != nil {
		return Stat{}, err
	}
	s.Added, s.Deleted = numstat(num)
	ct, err := git(ctx, top, "log", "-1", "--format=%ct")
	if err != nil {
		return Stat{}, err
	}
	if sec, err := strconv.ParseInt(strings.TrimSpace(ct), 10, 64); err == nil {
		s.LastCommit = time.Unix(sec, 0)
	}
	s.Touched = touched(top, paths, s.LastCommit)
	return s, nil
}

// touched is the latest of last, the changed paths' modification times and
// the time of top's .git (a linked worktree's .git file is written when the
// worktree is made). A path that can't be read is skipped.
func touched(top string, paths []string, last time.Time) time.Time {
	t := last
	later := func(p string) {
		if fi, err := os.Lstat(p); err == nil && fi.ModTime().After(t) {
			t = fi.ModTime()
		}
	}
	later(filepath.Join(top, ".git"))
	for i, p := range paths {
		if i == touchedPaths {
			break
		}
		later(filepath.Join(top, p))
	}
	return t
}

// numstat totals `git diff --numstat` output. Binary files ("-") count
// as no lines.
func numstat(out string) (added, deleted int) {
	for line := range strings.SplitSeq(out, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) < 3 {
			continue
		}
		a, _ := strconv.Atoi(f[0])
		d, _ := strconv.Atoi(f[1])
		added += a
		deleted += d
	}
	return added, deleted
}
