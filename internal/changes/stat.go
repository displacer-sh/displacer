package changes

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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

// Detector runs change detection for one worktree. It keeps the worktree's
// history against its base (the merge base, the commits since it and the
// last commit's time) until either checkout's HEAD moves, so a detection
// with no new commits runs git four times: both HEADs, the diff and the
// untracked files. Its zero value is ready to use.
type Detector struct {
	mu   sync.Mutex
	key  string // "<worktree HEAD> <base HEAD>" that hist is for
	hist history
}

// history is what a worktree's commits say: its top directory, the merge
// base with the base checkout, the commits since it and the time of the
// last one.
type history struct {
	top, mb string
	ahead   int
	last    time.Time
}

// history is the worktree's history, worked out again only when a HEAD
// has moved since the last call.
func (d *Detector) history(ctx context.Context, wtDir, baseDir string) (history, error) {
	out, err := git(ctx, wtDir, "rev-parse", "--show-toplevel", "HEAD")
	if err != nil {
		return history{}, err
	}
	top, head, ok := strings.Cut(strings.TrimSpace(out), "\n")
	if !ok {
		return history{}, fmt.Errorf("git rev-parse: unexpected output %q", out)
	}
	baseHead, err := git(ctx, baseDir, "rev-parse", "HEAD")
	if err != nil {
		return history{}, err
	}
	baseHead = strings.TrimSpace(baseHead)
	key := head + " " + baseHead
	d.mu.Lock()
	h, known := d.hist, d.key == key
	d.mu.Unlock()
	if known {
		return h, nil
	}
	h = history{top: realpath(top)}
	mb, err := git(ctx, wtDir, "merge-base", baseHead, "HEAD")
	if err != nil {
		return history{}, fmt.Errorf("no common history with the base checkout: %w", err)
	}
	h.mb = strings.TrimSpace(mb)
	n, err := git(ctx, h.top, "rev-list", "--count", h.mb+"..HEAD")
	if err != nil {
		return history{}, err
	}
	h.ahead, _ = strconv.Atoi(strings.TrimSpace(n))
	ct, err := git(ctx, h.top, "log", "-1", "--format=%ct")
	if err != nil {
		return history{}, err
	}
	if sec, err := strconv.ParseInt(strings.TrimSpace(ct), 10, 64); err == nil {
		h.last = time.Unix(sec, 0)
	}
	d.mu.Lock()
	d.key, d.hist = key, h
	d.mu.Unlock()
	return h, nil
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

// numstat reads `git diff --numstat -z --no-renames` output: the paths
// it lists and the lines added and removed. Binary files ("-") count as
// no lines.
func numstat(out string) (paths []string, added, deleted int) {
	for rec := range strings.SplitSeq(out, "\x00") {
		f := strings.SplitN(rec, "\t", 3)
		if len(f) < 3 || f[2] == "" {
			continue
		}
		a, _ := strconv.Atoi(f[0])
		d, _ := strconv.Atoi(f[1])
		added += a
		deleted += d
		paths = append(paths, filepath.FromSlash(f[2]))
	}
	return paths, added, deleted
}
