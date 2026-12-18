package daemon

import (
	"fmt"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// A worktree is stale when nobody seems to be working in it: the Map's
// worktree list leaves it out until asked to show it. Nothing is stopped
// or removed. Its last sign of work is controller.GitStat.Touched. A
// worktree whose directory is gone needs no rule, since discovery removes
// its overlay, and a squash-merged branch waits for staleQuiet.
const (
	// staleMerged is how long a worktree with nothing main lacks (no
	// commits of its own, no changed or new files) stays fresh.
	staleMerged = 3 * 24 * time.Hour
	// staleQuiet is how long any worktree stays fresh with no sign of work.
	staleQuiet = 14 * 24 * time.Hour
)

// staleOf says whether an up worktree is stale at now, and why. One with a
// coding agent at work or a container displacer is busy with isn't, and
// neither is one whose git state is unknown.
func staleOf(ov controller.Status, row MapWorktree, now time.Time) (bool, string) {
	g := ov.Git
	if row.Live || row.Agent != nil || g == nil || g.Touched.IsZero() {
		return false, ""
	}
	quiet := now.Sub(g.Touched)
	switch {
	case quiet >= staleQuiet:
		return true, "Untouched for " + days(quiet)
	case g.Ahead == 0 && g.Files == 0 && quiet >= staleMerged:
		return true, "Nothing main lacks, untouched for " + days(quiet)
	}
	return false, ""
}

// days is d in whole days.
func days(d time.Duration) string {
	n := int(d / (24 * time.Hour))
	if n == 1 {
		return "a day"
	}
	return fmt.Sprintf("%d days", n)
}
