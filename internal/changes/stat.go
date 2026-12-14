package changes

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// Stat is how far a worktree has moved from its base checkout, for a
// person to see at a glance: commits since the merge base, files changed
// (untracked ones too), lines added and removed in tracked files, and when
// the worktree last committed.
type Stat struct {
	Ahead      int
	Files      int
	Added      int
	Deleted    int
	LastCommit time.Time
}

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
	return s, nil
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
