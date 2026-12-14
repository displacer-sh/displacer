package controller

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/wire"
)

// Reloading an instance that runs. `displacer up` on an instance that's
// already up loads its compose file and .displacer.yaml again and applies
// the difference. A service the file adds starts where the defaults put
// it, and one it drops goes away. A service whose container's fingerprint
// (adopt.go) no longer matches what it would start now starts again, and
// nothing else does. Proxies and host routes stay, so callers keep their
// addresses. Saved placements don't change: the defaults only place new
// services. An overlay reloads its own file only, so a change to the base
// never restarts a worktree's forks.

// ReloadResult is what a reload changed.
type ReloadResult struct {
	Added     []string `json:"added,omitempty"`
	Removed   []string `json:"removed,omitempty"`
	Restarted []string `json:"restarted,omitempty"`
}

// serviceDiff is what changed between two loads of a compose file: the
// services added and removed, and those kept whose ports changed, so the
// proxies that stand in for them are made again.
type serviceDiff struct {
	added, removed, ports []string
}

func diffServices(old, cur *compose.Project) serviceDiff {
	var d serviceDiff
	for _, name := range cur.SortedNames() {
		o := old.Services[name]
		switch {
		case o == nil:
			d.added = append(d.added, name)
		case !reflect.DeepEqual(o.Ports, cur.Services[name].Ports):
			d.ports = append(d.ports, name)
		}
	}
	for _, name := range old.SortedNames() {
		if cur.Services[name] == nil {
			d.removed = append(d.removed, name)
		}
	}
	return d
}

// Reload applies proj and defs, loaded again from the instance's files,
// to the running instance; roles are the base's resolved roles, ignored
// for an overlay. If a new service can't run where it would go, nothing
// changes and Reload says why.
func (c *Controller) Reload(ctx context.Context, proj *compose.Project, defs *defaults.File, roles map[string]string) (ReloadResult, error) {
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	old, oldDefs, oldRoles := c.proj, c.defaults, c.roles
	diff := diffServices(old, proj)
	c.mu.Lock()
	c.proj, c.defaults = proj, defs
	if !c.IsOverlay() {
		c.roles = roles
	}
	c.mu.Unlock()
	undo := func() {
		c.mu.Lock()
		c.proj, c.defaults, c.roles = old, oldDefs, oldRoles
		c.mu.Unlock()
	}

	placed, origins, err := c.defaultPlacements(diff.added)
	if err != nil {
		undo()
		return ReloadResult{}, err
	}
	forks := c.newForks()
	for _, svc := range diff.added {
		if (!c.IsOverlay() || forks[svc]) && c.errTeamPlace(svc) == nil {
			if err := c.validate(ctx, svc, placed[svc]); err != nil {
				undo()
				return ReloadResult{}, err
			}
		}
	}
	c.mu.Lock()
	for svc, n := range placed {
		c.placement[svc] = n
	}
	for svc, o := range origins {
		c.origin[svc] = o
	}
	for svc := range forks {
		c.forks[svc] = true
	}
	c.forget(diff.removed)
	for _, svc := range diff.ports {
		c.forgetProxies(svc)
	}
	c.mu.Unlock()

	p := c.plan()
	c.removeUnplannedProxies(ctx, p)
	res := ReloadResult{Added: diff.added, Removed: diff.removed, Restarted: c.markChanged(ctx, p)}
	if err := c.reconcile(ctx); err != nil {
		c.problem("reload failed: %v", err)
		return res, err
	}
	if c.IsOverlay() {
		c.refreshRoutes()
	} else {
		c.startRoutes()
		c.noteOverlaysOf(diff.removed)
	}
	c.RefreshEnv(ctx)
	c.event("%s", res.summary(c.proj.File))
	return res, c.saveState()
}

func (r ReloadResult) summary(file string) string {
	var parts []string
	for _, x := range []struct {
		what string
		svcs []string
	}{{"added", r.Added}, {"removed", r.Removed}, {"restarted", r.Restarted}} {
		if len(x.svcs) > 0 {
			parts = append(parts, x.what+" "+strings.Join(x.svcs, ", "))
		}
	}
	if len(parts) == 0 {
		return "reloaded " + file + ": nothing changed"
	}
	return "reloaded " + file + ": " + strings.Join(parts, "; ")
}

// newForks are the services an overlay must run itself because its base
// lacks them; nil for a base.
func (c *Controller) newForks() map[string]bool {
	if !c.IsOverlay() {
		return nil
	}
	c.base.mu.RLock()
	baseProj := c.base.proj
	c.base.mu.RUnlock()
	out := map[string]bool{}
	for name := range c.proj.Services {
		if baseProj.Services[name] == nil {
			out[name] = true
		}
	}
	return out
}

// forget drops what the instance keeps about services the file no longer
// has. Their containers go in the reconcile that follows. c.mu is held.
func (c *Controller) forget(removed []string) {
	for _, svc := range removed {
		for _, m := range []map[string]string{c.placement, c.busy, c.built} {
			delete(m, svc)
		}
		for _, m := range []map[string]bool{c.forks, c.pinned, c.own} {
			delete(m, svc)
		}
		delete(c.origin, svc)
		delete(c.needs, svc)
		delete(c.away, svc)
		for key := range c.hostPorts {
			if s, _, _ := strings.Cut(key, ":"); s == svc {
				delete(c.hostPorts, key)
			}
		}
	}
}

// forgetProxies marks svc's proxies as not made, so the reconcile makes
// them again with its current ports. c.mu is held.
func (c *Controller) forgetProxies(svc string) {
	for sl := range c.applied {
		if _, s := splitSlot(sl); s == svc {
			delete(c.applied, sl)
		}
	}
}

// removeUnplannedProxies removes the proxies of services the plan no
// longer has. A node that doesn't answer keeps them until it is torn down.
func (c *Controller) removeUnplannedProxies(ctx context.Context, p plan) {
	c.mu.RLock()
	var gone []string
	for sl := range c.applied {
		if _, ok := p.slots[sl]; !ok {
			gone = append(gone, sl)
		}
	}
	c.mu.RUnlock()
	slices.Sort(gone)
	for _, sl := range gone {
		n, svc := splitSlot(sl)
		if c.skip(n, nil) {
			continue
		}
		if err := c.nodeFor(n).RemoveProxy(ctx, wire.Ref{Project: c.id, Service: svc}); err != nil && !c.skip(n, err) {
			c.log.Warn("reload: remove proxy", "node", n, "service", svc, "err", err)
			continue
		}
		c.mu.Lock()
		delete(c.applied, sl)
		c.mu.Unlock()
	}
}

// markChanged asks each node the instance runs on for its containers and
// marks the services whose fingerprint differs from what they'd start
// with now as not running, so the reconcile starts them again. It returns
// those services. A node that doesn't answer keeps what it runs.
func (c *Controller) markChanged(ctx context.Context, p plan) []string {
	var out []string
	for _, n := range sortedKeys(p.used) {
		if c.skip(n, nil) {
			continue
		}
		have, err := c.nodeFor(n).Status(ctx, c.id)
		if err != nil {
			if !c.skip(n, err) {
				c.log.Warn("reload: status", "node", n, "err", err)
			}
			continue
		}
		c.mu.RLock()
		running := make(map[string]bool, len(c.running))
		for k, v := range c.running {
			running[k] = v
		}
		c.mu.RUnlock()
		want := func(svc string) string { return c.fingerprintOf(svc, c.runSpec(svc, n)) }
		for _, sl := range changedSlots(n, p, have, running, want) {
			c.mu.Lock()
			delete(c.running, sl)
			c.mu.Unlock()
			_, svc := splitSlot(sl)
			out = append(out, svc)
		}
	}
	slices.Sort(out)
	return out
}

// changedSlots are the slots on node n whose running service container
// carries a fingerprint other than the one want gives. A container with no
// fingerprint, from an older agent, can't be compared and is left alone,
// as is a slot the plan no longer runs (the reconcile removes it).
func changedSlots(n string, p plan, have []wire.ContainerState, running map[string]bool, want func(svc string) string) []string {
	var out []string
	for _, cs := range have {
		if cs.Role != "service" || cs.Shared != "" || cs.Service == "" || cs.Fingerprint == "" {
			continue
		}
		sl := slot(n, cs.Service)
		if !running[sl] || !p.slots[sl].real {
			continue
		}
		if cs.Fingerprint != want(cs.Service) {
			out = append(out, sl)
		}
	}
	slices.Sort(out)
	return out
}

// noteOverlaysOf tells each overlay that still uses a service the base
// dropped how to run its own.
func (c *Controller) noteOverlaysOf(removed []string) {
	if len(removed) == 0 {
		return
	}
	c.mu.RLock()
	list := make([]*Controller, 0, len(c.overlays))
	for o := range c.overlays {
		list = append(list, o)
	}
	c.mu.RUnlock()
	for _, o := range list {
		for _, svc := range removed {
			if o.proj.Services[svc] != nil && !o.isForked(svc) {
				o.event("%s is gone from the base; `displacer up` in this worktree runs its own", svc)
			}
		}
	}
}
