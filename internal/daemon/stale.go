package daemon

import (
	"fmt"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// A worktree is inactive (Stale on the wire) when nobody seems to be
// working in it: the Map's worktree list folds it behind a count until
// asked to show it. Nothing is stopped or removed. Its last sign of work
// is controller.GitStat.Touched. Coding agents make worktrees by the
// dozen and leave them, so the list keeps only what was touched within
// a working session. A worktree whose directory is gone needs no rule,
// since discovery removes its overlay, and a squash-merged branch waits
// for staleQuiet.
const (
	// staleMerged is how long a worktree with nothing main lacks (no
	// commits of its own, no changed or new files) stays active.
	staleMerged = time.Hour
	// staleQuiet is how long any worktree stays active with no sign of work.
	staleQuiet = 4 * time.Hour
)

// staleOf says whether an up worktree is inactive at now, and why. One with a
// coding agent at work or a container displacer is busy with isn't, and
// neither is one whose git state is unknown.
func staleOf(ov controller.Status, row MapWorktree, now time.Time) (bool, string) {
	g := ov.Git
	if row.Live || row.Agent != nil || g == nil || g.Touched.IsZero() {
		return false, ""
	}
	quiet := now.Sub(g.Touched)
	switch {
	case g.Ahead == 0 && g.Files == 0 && quiet >= staleMerged:
		return true, "Nothing main lacks, untouched for " + days(quiet)
	case quiet >= staleQuiet:
		return true, "Untouched for " + days(quiet)
	}
	return false, ""
}

// days is d in whole days, or in whole hours under two days.
func days(d time.Duration) string {
	if d < 48*time.Hour {
		n := int(d / time.Hour)
		if n == 1 {
			return "an hour"
		}
		return fmt.Sprintf("%d hours", n)
	}
	return fmt.Sprintf("%d days", int(d/(24*time.Hour)))
}
