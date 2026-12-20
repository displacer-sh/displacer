package instance

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Finder answers OverlayFiles for a loop that asks every few seconds. It
// keeps each base's repository layout and its list of worktrees, and runs
// git again only when the repository's worktrees directory has changed
// (git worktree add, remove and prune change it) or findAgain has passed.
// Whether each worktree still has the compose file is checked on every
// call, so a worktree deleted outside git is noticed at once. Its zero
// value is ready to use.
type Finder struct {
	mu    sync.Mutex
	bases map[string]*found
}

// findAgain is how long a Finder trusts a worktree list whose directory
// looks unchanged: a worktree moved by git changes only files inside it.
const findAgain = time.Minute

// found is what a Finder knows of one base.
type found struct {
	at    time.Time // when git last ran for it
	stamp time.Time // the worktrees directory's modification time then
	main  bool      // baseFile is in a repository's main worktree
	dir   string    // the repository's common git directory
	rel   string    // baseFile relative to the worktree's top
	paths []string  // the linked worktrees' tops
}

// OverlayFiles is the package's OverlayFiles, from what f knows when the
// repository's worktrees are as they were.
func (f *Finder) OverlayFiles(baseFile string) ([]string, error) {
	f.mu.Lock()
	b := f.bases[baseFile]
	f.mu.Unlock()
	if b == nil || time.Since(b.at) > findAgain || (b.main && !worktreesStamp(b.dir).Equal(b.stamp)) {
		nb, err := find(baseFile)
		if err != nil {
			return nil, err
		}
		b = nb
		f.mu.Lock()
		if f.bases == nil {
			f.bases = map[string]*found{}
		}
		f.bases[baseFile] = b
		f.mu.Unlock()
	}
	var files []string
	for _, p := range b.paths {
		file := filepath.Join(p, b.rel)
		if _, err := os.Stat(file); err == nil {
			files = append(files, file)
		}
	}
	return files, nil
}

// find runs git for baseFile's worktrees.
func find(baseFile string) (*found, error) {
	b := &found{at: time.Now()}
	g, err := gitInfo(filepath.Dir(baseFile))
	if err != nil || g.gitDir != g.commonDir {
		return b, nil
	}
	rel, err := filepath.Rel(g.top, realpath(baseFile))
	if err != nil || strings.HasPrefix(rel, "..") {
		return b, nil
	}
	b.main, b.dir, b.rel = true, g.commonDir, rel
	b.stamp = worktreesStamp(g.commonDir) // before the list, so a change during it is seen next time
	ws, err := listWorktrees(g.top)
	if err != nil {
		return nil, err
	}
	for _, w := range ws {
		b.paths = append(b.paths, w.path)
	}
	return b, nil
}

// worktreesStamp is the modification time of the git directory's
// worktrees directory, or zero when it has none.
func worktreesStamp(gitDir string) time.Time {
	fi, err := os.Stat(filepath.Join(gitDir, "worktrees"))
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}
