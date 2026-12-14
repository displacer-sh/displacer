package daemon

import (
	"context"
	"os"
	"time"

	"displacer.sh/displacer/internal/instance"
)

// discoverLoop gives every linked worktree of a running base its own
// overlay, and stops overlays whose worktree is gone. An overlay without
// forks runs nothing, so creating one costs nothing until a service is
// forked. This works however the worktree was made (coding agents, git).
func (d *Daemon) discoverLoop(ctx context.Context) {
	t := time.NewTicker(d.cfg.Daemon.DiscoverEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.discover(ctx)
		}
	}
}

// knownInstance is what discover needs of a running instance.
type knownInstance struct {
	overlay bool
	up      bool
}

// discover runs one round of discoverLoop: it starts overlays for new
// worktrees, removes those whose worktree is gone, and forgets suppressions
// for worktrees that no longer exist.
func (d *Daemon) discover(ctx context.Context) {
	d.mu.Lock()
	var bases []string
	byFile := map[string]knownInstance{}
	for _, p := range d.projects {
		overlay := p.ctl != nil && p.ctl.IsOverlay()
		byFile[p.file] = knownInstance{overlay: overlay, up: p.state == "up"}
		if p.ctl != nil && !overlay && p.state == "up" {
			bases = append(bases, p.file)
		}
	}
	d.mu.Unlock()
	present := d.startNew(ctx, bases, byFile)
	d.removeGone(ctx, byFile)
	d.mu.Lock()
	for f := range d.suppressed {
		if !present[f] {
			delete(d.suppressed, f)
		}
	}
	d.mu.Unlock()
}

// startNew starts an overlay, in the background, for each worktree of the
// bases that has none yet and isn't suppressed or already starting. One
// that fails to start is suppressed, so it isn't retried every few seconds;
// `displacer up` in the worktree retries it. startNew returns every overlay
// compose file it found.
func (d *Daemon) startNew(ctx context.Context, bases []string, byFile map[string]knownInstance) map[string]bool {
	present := map[string]bool{}
	for _, b := range bases {
		files, err := instance.OverlayFiles(b)
		if err != nil {
			continue
		}
		for _, f := range files {
			present[f] = true
			if _, known := byFile[f]; known || d.isSuppressed(f) || d.isPending(f) {
				continue
			}
			d.setPending(f, true)
			d.goTracked(func() {
				defer d.setPending(f, false)
				if _, err := d.start(ctx, f, ""); err != nil {
					d.note("worktree %s: %v", f, err)
					d.suppress(f)
				}
			})
		}
	}
	return present
}

// removeGone removes each running overlay whose compose file is gone, and
// its databases with it.
func (d *Daemon) removeGone(ctx context.Context, byFile map[string]knownInstance) {
	for f, in := range byFile {
		if !in.overlay || !in.up {
			continue
		}
		if _, err := os.Stat(f); err == nil {
			continue
		}
		d.mu.Lock()
		var id string
		for k, p := range d.projects {
			if p.file == f {
				id = k
			}
		}
		d.mu.Unlock()
		if id != "" {
			d.note("worktree of %s was removed; removing its overlay and its databases", id)
			tctx, cancel := context.WithTimeout(ctx, time.Minute)
			_ = d.Remove(tctx, id)
			cancel()
		}
	}
}

// suppress keeps discovery from starting the overlay in file on its own.
func (d *Daemon) suppress(file string) {
	d.mu.Lock()
	d.suppressed[file] = true
	d.mu.Unlock()
}

func (d *Daemon) unsuppress(file string) {
	d.mu.Lock()
	delete(d.suppressed, file)
	d.mu.Unlock()
}

func (d *Daemon) isSuppressed(file string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.suppressed[file]
}

// setPending marks the overlay in file as being started by discovery, or
// no longer.
func (d *Daemon) setPending(file string, on bool) {
	d.mu.Lock()
	if on {
		d.pending[file] = true
	} else {
		delete(d.pending, file)
	}
	d.mu.Unlock()
}

func (d *Daemon) isPending(file string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pending[file]
}
