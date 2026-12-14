package daemon

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"displacer.sh/displacer/internal/controller"
)

// Down tears a project down and forgets it. An overlay's databases are
// kept, so `displacer up` in the worktree picks up its data again.
func (d *Daemon) Down(ctx context.Context, name string) error { return d.down(ctx, name, false) }

// Remove is Down for an overlay whose worktree is gone for good: its
// databases on the base's servers are dropped too.
func (d *Daemon) Remove(ctx context.Context, name string) error { return d.down(ctx, name, true) }

// down stops instance name and forgets it; forGood drops an overlay's
// databases too, once nothing forked still holds a connection, and sweeps
// its builds. A waiting project only needs forgetting. A base whose
// overlays still run refuses. A stopped overlay is suppressed, so
// discovery leaves it down until `displacer up` in its worktree.
func (d *Daemon) down(ctx context.Context, name string, forGood bool) error {
	d.mu.Lock()
	p := d.projects[name]
	if p == nil {
		d.mu.Unlock()
		return fmt.Errorf("%w %q", ErrNotFound, name)
	}
	if p.state == "waiting" {
		delete(d.projects, name)
		d.mu.Unlock()
		d.saveRegistry()
		d.lifecycle(name, controller.StateDown, "project "+name+" is down")
		return nil
	}
	if p.state != "up" {
		d.mu.Unlock()
		return fmt.Errorf("project %q is %s", name, p.state)
	}
	if !p.ctl.IsOverlay() {
		var overlays []string
		for id, o := range d.projects {
			if o.ctl != nil && o.ctl.IsOverlay() && o.ctl.Identity().Project == name {
				overlays = append(overlays, id)
			}
		}
		if len(overlays) > 0 {
			d.mu.Unlock()
			sort.Strings(overlays)
			return fmt.Errorf("worktree overlays still use %s: %s; stop them first (`displacer down --project ID`)",
				name, strings.Join(overlays, ", "))
		}
	}
	p.state = controller.StateStopping
	d.mu.Unlock()
	p.ctl.Down(ctx)
	if forGood {
		if err := p.ctl.DropDatabases(ctx); err != nil {
			d.note("%s: %v", name, err)
		}
	}
	d.mu.Lock()
	delete(d.projects, name)
	if p.ctl.IsOverlay() {
		d.suppressed[p.file] = true
	}
	d.mu.Unlock()
	d.saveRegistry()
	d.lifecycle(name, controller.StateDown, "project "+name+" is down")
	if forGood && p.ctl.IsOverlay() {
		if base, err := d.controller(p.ctl.Identity().Project); err == nil {
			d.sweepBuilds(base)
		}
	}
	return nil
}
