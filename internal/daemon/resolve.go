package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/instance"
)

// A directory names a project by containment: the deepest running instance
// it's in. A linked worktree is often inside the main checkout (coding
// agents put them in .claude/worktrees), so until its own overlay is up the
// base contains it too. The base is never the answer there: what someone
// means for their branch would act on the services everyone shares.

// WorktreeError is ResolveProject's error for a directory in a worktree
// whose overlay isn't running.
type WorktreeError struct {
	Dir     string // where the worktree has the project
	Project string // the base's project
	Base    string // the base's directory
	Missing bool   // the worktree has no compose file there, so it can't have an overlay
}

func (e *WorktreeError) Error() string {
	if e.Missing {
		return fmt.Sprintf("the worktree at %s has no compose file, so it has no services of its own; project %s's shared base is in %s",
			e.Dir, e.Project, e.Base)
	}
	return fmt.Sprintf("the worktree at %s has no running overlay of project %s yet; displacer starts one within a few seconds of a worktree being made, "+
		"and `displacer up` there starts it or says why it can't (the shared base is in %s)", e.Dir, e.Project, e.Base)
}

// awaitEvery is how often AwaitProject looks again.
const awaitEvery = 250 * time.Millisecond

// ResolveProject finds the running project that contains dir (the deepest
// project directory that is dir or one of its parents). In a git worktree
// it's the worktree's overlay or a [WorktreeError], never the base.
func (cl *Client) ResolveProject(ctx context.Context, dir string) (string, error) {
	p, err := cl.resolve(ctx, dir)
	return p.Name, err
}

// AwaitProject is ResolveProject, waiting up to wait for a worktree's
// overlay that is still starting.
func (cl *Client) AwaitProject(ctx context.Context, dir string, wait time.Duration) (string, error) {
	end := time.Now().Add(wait)
	for {
		p, err := cl.resolve(ctx, dir)
		var we *WorktreeError
		starting := err == nil && p.State == controller.StateStarting || errors.As(err, &we) && !we.Missing
		if !starting || time.Now().After(end) {
			return p.Name, err
		}
		select {
		case <-ctx.Done():
			return p.Name, err
		case <-time.After(awaitEvery):
		}
	}
}

// resolve is the project ResolveProject names.
func (cl *Client) resolve(ctx context.Context, dir string) (ProjectInfo, error) {
	in, err := cl.Info(ctx)
	if err != nil {
		return ProjectInfo{}, err
	}
	if dir == "" {
		dir = "."
	}
	if len(in.Projects) == 0 {
		return ProjectInfo{}, errors.New("no projects are running (start one with `displacer up`)")
	}
	dir = realDir(dir)
	best, found := ProjectInfo{}, false
	if name := ProjectFor(dir, in.Projects); name != "" {
		best, found = projectNamed(in.Projects, name)
	}
	if co, ok := instance.CheckoutOf(dir); ok && co.Linked() && (!found || !instance.Within(co.Top, realDir(best.Dir))) {
		if p, err := overlayFor(co, dir, best, in.Projects); p.Name != "" || err != nil {
			return p, err
		}
	}
	if found {
		return best, nil
	}
	names := make([]string, len(in.Projects))
	for i, p := range in.Projects {
		names[i] = p.Name
	}
	return ProjectInfo{}, fmt.Errorf("no running project contains %s (running: %s); use --project", dir, strings.Join(names, ", "))
}

// overlayFor is the overlay for dir in the linked worktree co, which no
// project in the worktree contains, or a WorktreeError when it isn't
// running. holder is the project around the worktree, if there is one.
// It's neither when the repository has no project that dir would be in.
func overlayFor(co instance.Checkout, dir string, holder ProjectInfo, projects []ProjectInfo) (ProjectInfo, error) {
	for _, p := range projects {
		pd := realDir(p.Dir)
		if p.Instance != instance.BaseName || !instance.Within(co.Main, pd) || instance.Within(co.Top, pd) {
			continue
		}
		rel, err := filepath.Rel(co.Main, pd)
		if err != nil {
			continue
		}
		at := filepath.Join(co.Top, rel)
		if p.Name != holder.Name && !instance.Within(at, dir) {
			continue
		}
		for _, o := range projects {
			if realDir(o.Dir) == at {
				return o, nil
			}
		}
		_, serr := os.Stat(filepath.Join(at, filepath.Base(p.File)))
		return ProjectInfo{}, &WorktreeError{Dir: at, Project: p.Name, Base: p.Dir, Missing: errors.Is(serr, os.ErrNotExist)}
	}
	return ProjectInfo{}, nil
}

// projectNamed is the project called name.
func projectNamed(projects []ProjectInfo, name string) (ProjectInfo, bool) {
	for _, p := range projects {
		if p.Name == name {
			return p, true
		}
	}
	return ProjectInfo{}, false
}

// realDir is dir, absolute and with symlinks resolved where it can be.
func realDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}
