package instance

import (
	"path/filepath"
	"strings"
)

// Checkout is the git checkout a directory is in.
type Checkout struct {
	Top  string // its top directory
	Main string // the top of the repository's main worktree; Top itself there
}

// Linked reports whether it's a linked worktree rather than the main one.
func (c Checkout) Linked() bool { return c.Top != c.Main }

// CheckoutOf is the checkout dir is in. It's false when dir isn't in git,
// or its repository has no main worktree (a bare one).
func CheckoutOf(dir string) (Checkout, bool) {
	g, err := gitInfo(dir)
	if err != nil {
		return Checkout{}, false
	}
	if g.gitDir == g.commonDir {
		return Checkout{Top: g.top, Main: g.top}, true
	}
	if filepath.Base(g.commonDir) != ".git" {
		return Checkout{}, false
	}
	return Checkout{Top: g.top, Main: filepath.Dir(g.commonDir)}, true
}

// InCheckout is the project directory to use for someone working in dir
// who was set up for project: project's own path in dir's checkout, when
// both are in the same repository, else dir. A session set up for the main
// checkout that works in a worktree gets the worktree's project this way.
func InCheckout(project, dir string) string {
	if dir == "" {
		return project
	}
	at, ok := CheckoutOf(dir)
	if !ok {
		return dir
	}
	from, ok := CheckoutOf(project)
	if !ok || from.Main != at.Main {
		return dir
	}
	abs, err := filepath.Abs(project)
	if err != nil {
		return dir
	}
	rel, err := filepath.Rel(from.Top, realpath(abs))
	if err != nil {
		return dir
	}
	return filepath.Join(at.Top, rel)
}

// Within reports whether path is dir or under it. Both are absolute, with
// symlinks resolved.
func Within(dir, path string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}
