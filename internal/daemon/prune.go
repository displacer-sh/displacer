package daemon

import (
	"context"
	"errors"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/instance"
)

// pruneRetries is how often the sweep after a base's Up tries again when
// its database server doesn't answer yet, pruneWait apart.
const (
	pruneRetries = 3
	pruneWait    = 5 * time.Second
)

// PruneDatabases drops (or with dryRun lists) the worktree databases on
// the servers of id's base that no worktree of its repository uses any
// more. id may name the base or one of its overlays.
func (d *Daemon) PruneDatabases(ctx context.Context, id string, dryRun bool) ([]controller.PrunedDatabase, error) {
	c, err := d.controller(id)
	if err != nil {
		return nil, err
	}
	if c.IsOverlay() {
		if c, err = d.controller(c.Identity().Project); err != nil {
			return nil, err
		}
	}
	return pruneDatabases(ctx, c, dryRun)
}

// pruneDatabases prunes base c's databases that no worktree of its
// repository uses.
func pruneDatabases(ctx context.Context, c *controller.Controller, dryRun bool) ([]controller.PrunedDatabase, error) {
	base := c.Identity().BaseFile
	return c.PruneDatabases(ctx, func() ([]string, error) { return instance.WorktreeInstances(base) }, dryRun)
}

// sweepBuilds deletes the builds of a base's gone worktrees once it is
// up, in the background, on this machine and every server it reaches
// (controller.ForgetGoneBuilds). A server that isn't connected now is
// swept the next time the base comes up. A base outside git, or in a
// linked worktree, has no worktrees that can have gone.
func (d *Daemon) sweepBuilds(c *controller.Controller) {
	if c.IsOverlay() {
		return
	}
	d.goTracked(func() {
		live, err := instance.WorktreeInstances(c.Identity().BaseFile)
		if err != nil {
			return
		}
		d.mu.Lock()
		others := make([]string, 0, len(d.projects))
		for id := range d.projects {
			others = append(others, id)
		}
		d.mu.Unlock()
		var servers []string
		for _, l := range d.mesh.Links() {
			if _, ok, _ := d.server(l.Name); ok && l.Connected {
				servers = append(servers, l.Name)
			}
		}
		ctx, cancel := context.WithTimeout(d.ctx, 5*time.Minute)
		defer cancel()
		if err := c.ForgetGoneBuilds(ctx, live, others, servers); err != nil && ctx.Err() == nil {
			d.note("%s: removing gone worktrees' builds: %v", c.Identity().Project, err)
		}
	})
}

// sweepAfterUp prunes a base's leftover worktree databases once it is up,
// in the background: the worktrees removed while the daemon wasn't
// watching, or after `displacer down` in them. A base outside git has no
// worktrees, so its sweep is skipped without a note.
func (d *Daemon) sweepAfterUp(c *controller.Controller) {
	if c.IsOverlay() || len(c.Project().Databases()) == 0 {
		return
	}
	d.goTracked(func() {
		for try := 1; ; try++ {
			ctx, cancel := context.WithTimeout(d.ctx, time.Minute)
			_, err := pruneDatabases(ctx, c, false)
			cancel()
			switch {
			case err == nil:
				return
			case errors.Is(err, controller.ErrWorktreesUnknown):
				d.log.Info("database sweep skipped", "project", c.Identity().Project, "err", err)
				return
			case try == pruneRetries:
				d.note("%s: sweeping worktree databases: %v", c.Identity().Project, err)
				return
			}
			select {
			case <-time.After(pruneWait):
			case <-d.ctx.Done():
				return
			}
		}
	})
}
