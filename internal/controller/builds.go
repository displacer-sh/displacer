package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/wire"
)

// A gone worktree's builds stay wherever they were built: an image on
// the laptop or a Docker agent, a build in a cluster's registry or a
// team's. After its base comes up, the daemon asks every machine it
// reaches to delete the builds of this project's instances that no
// worktree has any more (ForgetGoneBuilds), as it drops their databases.
//
// Build tags don't mark where the instance ends and the service starts
// (displacer-<project>-<instance>-<service>:dev), so nothing is parsed:
// the tags live instances use are named exactly, and a tag of another
// project whose name starts with this one's is left alone. Machines keep
// what a workload runs, so a wrong guess costs at most a rebuild.

// buildPrefix is the start of every build tag of instance id's project.
func buildPrefix(id string) string { return "displacer-" + strings.ReplaceAll(id, ".", "-") + "-" }

// forgetParams is what machines need to delete the builds of c's gone
// instances; false when c builds nothing. c is the base, live the
// instances of its worktrees, and others every instance the daemon has.
// The project's own instances among others are live and never forgotten.
func (c *Controller) forgetParams(live, others []string) (wire.ForgetBuilds, bool) {
	var svcs []string
	for name, s := range c.proj.Services {
		if s.Build != nil {
			svcs = append(svcs, name)
		}
	}
	if len(svcs) == 0 {
		return wire.ForgetBuilds{}, false
	}
	slices.Sort(svcs)
	ids := []string{c.id}
	for _, inst := range live {
		ids = append(ids, instance.ID(c.id, inst))
	}
	c.mu.RLock()
	for o := range c.overlays {
		ids = append(ids, o.id)
	}
	c.mu.RUnlock()

	p := wire.ForgetBuilds{Prefix: buildPrefix(c.id), Services: svcs}
	for _, id := range ids {
		for _, s := range svcs {
			p.Live = append(p.Live, ImageTag(id, c.proj.Services[s]))
		}
	}
	for _, o := range others {
		if o == c.id || strings.HasPrefix(o, c.id+".") {
			continue
		}
		if op := buildPrefix(o); strings.HasPrefix(op, p.Prefix) {
			p.Others = append(p.Others, op)
		}
	}
	return p, true
}

// ForgetGoneBuilds deletes the builds of c's gone instances on this
// machine and on servers. c is the base.
// An agent too old to forget builds is skipped: it keeps them until it's
// redeployed.
func (c *Controller) ForgetGoneBuilds(ctx context.Context, live, others, servers []string) error {
	if c.IsOverlay() {
		return fmt.Errorf("%s is a worktree overlay; sweep from its base %s", c.id, c.ident.Project)
	}
	p, ok := c.forgetParams(live, others)
	if !ok {
		return nil
	}
	var errs []error
	names := append([]string{c.localName()}, servers...)
	for _, name := range names {
		out, err := c.nodeFor(name).ForgetBuilds(ctx, p)
		if errors.Is(err, ErrUnsupported) {
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
		for _, t := range out.Removed {
			c.event("removed %s on %s: its worktree is gone", t, name)
		}
	}
	return errors.Join(errs...)
}
