package controller

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

// Up brings the instance up on the nodes its services are placed on and
// binds its host routes. On failure the caller should call Down.
func (c *Controller) Up(ctx context.Context) error {
	c.setPhase(StateStarting)
	if err := c.up(ctx); err != nil {
		return err
	}
	c.setPhase("")
	c.lifecycle(StateUp, "%s is up on %v", c.id, sortedKeys(c.usedNodes()))
	return nil
}

// up is Up without the lifecycle events. An overlay starts from a clean
// slate: what's left on its nodes from an earlier run isn't tracked, so
// it's torn down first. A base instead keeps what still runs from before
// (adopt.go).
func (c *Controller) up(ctx context.Context) error {
	if err := c.loadState(); err != nil {
		return err
	}
	for _, w := range c.proj.Warnings() {
		c.event("warning: %s", w)
	}
	if err := c.ensureStateDir(); err != nil {
		return err
	}
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	if err := c.preparePlacements(ctx); err != nil {
		return err
	}
	c.noteHostNetwork()
	if c.IsOverlay() {
		for _, n := range c.knownNodes() {
			if err := c.nodeFor(n).Teardown(ctx, c.id); err != nil && !errors.Is(err, ErrNotConnected) {
				return fmt.Errorf("clean up %s: %w", n, err)
			}
		}
		c.base.addOverlay(c)
	} else {
		c.startRoutes()
		c.adopting = true
	}
	c.atUp = true
	err := c.reconcile(ctx)
	c.adopting, c.atUp = false, false
	if err != nil {
		c.problem("up failed: %v", err)
		return err
	}
	if c.IsOverlay() {
		c.refreshRoutes()
	}
	if err := c.saveState(); err != nil {
		return err
	}
	c.RefreshEnv(ctx)
	return nil
}

// ensureStateDir makes the project's .displacer directory. It holds state
// and the env file, never anything to commit, so the first run also
// writes a .gitignore that keeps git out of it.
func (c *Controller) ensureStateDir() error {
	if err := os.MkdirAll(c.dir(), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", c.dir(), err)
	}
	if gi := filepath.Join(c.dir(), ".gitignore"); !fileExists(gi) {
		_ = os.WriteFile(gi, []byte("*\n"), 0o644)
	}
	return nil
}

// preparePlacements settles where each service starts before up
// reconciles: services come home from unreachable servers (Deps.Home),
// the team's base is joined, an overlay forks the services its base
// lacks, and jobs follow their parents. Jobs follow before validating,
// since a job's own entry doesn't count. Callers hold placeMu.
func (c *Controller) preparePlacements(ctx context.Context) error {
	if c.home {
		c.homeAtUp(ctx)
	}
	c.ensureTeamBase(ctx)
	if c.IsOverlay() {
		c.mu.Lock()
		for name := range c.proj.Services {
			if c.base.proj.Services[name] == nil {
				c.forks[name] = true
			}
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	notes := c.followParents()
	c.mu.Unlock()
	for _, n := range notes {
		c.event("%s", n)
	}
	for _, svc := range c.proj.SortedNames() {
		if c.forked(svc) && c.errTeamPlace(svc) == nil {
			if err := c.validate(ctx, svc, c.placementOf(svc)); err != nil {
				return err
			}
		}
	}
	return nil
}

// Down closes the host routes and removes the instance's containers from
// every node it used.
// Nodes that don't answer are owed the teardown, and the state is saved so
// the next run tidies them when they answer.
func (c *Controller) Down(ctx context.Context) {
	c.setPhase(StateStopping)
	c.lifecycle(StateStopping, "tearing down %s", c.id)
	c.removeEnv()
	if c.IsOverlay() {
		c.base.removeOverlay(c)
	}
	c.mu.Lock()
	for k, l := range c.routes {
		_ = l.Close()
		delete(c.routes, k)
	}
	c.routesStarted = false
	c.mu.Unlock()
	owes := false
	for _, n := range c.knownNodes() {
		if c.skip(n, nil) {
			owes = true
			continue
		}
		if err := c.nodeFor(n).Teardown(ctx, c.id); err != nil {
			if c.skip(n, err) {
				owes = true
				continue
			}
			c.problem("teardown on %s: %v", n, err)
		}
	}
	if owes {
		_ = c.saveState()
	}
}

// knownNodes is every node this instance has or may have containers on:
// this machine, the "remote" node, and every node used or placed on.
func (c *Controller) knownNodes() []string {
	set := c.usedNodes()
	set[c.localName()] = true
	if c.remote != "" {
		set[c.remote] = true
	}
	c.mu.RLock()
	for svc, n := range c.placement {
		if !c.IsOverlay() || c.forks[svc] {
			set[n] = true
		}
	}
	c.mu.RUnlock()
	return sortedKeys(set)
}

func (c *Controller) usedNodes() map[string]bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := map[string]bool{}
	for k, v := range c.used {
		out[k] = v
	}
	return out
}

// forked reports whether the instance runs svc itself: every service in a
// base, the forked ones in an overlay.
func (c *Controller) forked(svc string) bool {
	if !c.IsOverlay() {
		return true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.forks[svc]
}

func (c *Controller) addOverlay(o *Controller) {
	c.mu.Lock()
	c.overlays[o] = true
	c.mu.Unlock()
}

func (c *Controller) removeOverlay(o *Controller) {
	c.mu.Lock()
	delete(c.overlays, o)
	c.mu.Unlock()
}

// retargetOverlays re-plans the base's overlays after it moved a service,
// so their proxies point straight at its new node.
func (c *Controller) retargetOverlays(ctx context.Context) {
	c.mu.RLock()
	list := make([]*Controller, 0, len(c.overlays))
	for o := range c.overlays {
		list = append(list, o)
	}
	c.mu.RUnlock()
	sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
	for _, o := range list {
		o.placeMu.Lock()
		if err := o.reconcile(ctx); err != nil {
			o.event("following the base: %v", err)
		}
		o.placeMu.Unlock()
	}
}

func (c *Controller) setBusy(svc, what string) {
	c.mu.Lock()
	if what == "" {
		delete(c.busy, svc)
	} else {
		c.busy[svc] = what
	}
	c.mu.Unlock()
}

// validate checks svc can run on node n, connecting to n if needed.
func (c *Controller) validate(ctx context.Context, svc, n string) error {
	s := c.proj.Services[svc]
	if s == nil {
		return fmt.Errorf("unknown service %q", svc)
	}
	if why := s.Tied(); n != c.localName() && why != "" {
		return fmt.Errorf("%s %s, so it can only run on this machine (%s)", svc, why, c.localName())
	}
	if n == c.localName() {
		return c.checkHostPorts(ctx, svc, n)
	}
	if err := c.nodes.Ensure(ctx, n); err != nil {
		return fmt.Errorf("%s: %w", svc, err)
	}
	caps, err := c.nodeFor(n).Caps(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", svc, err)
	}
	if err := canRun(s, svc, n, caps); err != nil {
		return err
	}
	if err := c.checkSpec(ctx, svc, n); err != nil {
		return err
	}
	if err := c.checkHostPorts(ctx, svc, n); err != nil {
		return err
	}
	for _, f := range c.proj.NetworkSharers(svc) { // they go where svc goes
		if err := c.validate(ctx, f, n); err != nil {
			return err
		}
	}
	return nil
}

// canRun refuses a service a node's engine can't run, before anything
// stops.
func canRun(s *compose.Service, svc, n string, caps wire.Caps) error {
	why := ""
	switch {
	case s.HasBind() && !caps.BindMounts:
		why = "bind-mounts host paths"
	case len(s.Sources()) > 0 && !caps.SyncedSource:
		why = "bind-mounts its source, and that node's agent is too old to keep a copy of it"
	case s.Build != nil && !caps.Build:
		why = "is built from source, and builds there aren't supported yet"
	case s.Build != nil && !caps.LocalImages:
		why = "is built from source, and " + caps.Engine + " runs only images from a registry"
	case hasNamed(s) && !caps.VolumeMoves:
		why = "has named volumes, and they can't be moved there yet"
	case s.NetworkOf != "" && slices.Contains(caps.Unsupported, "network_mode"):
		why = "shares " + s.NetworkOf + "'s network (network_mode: service:" + s.NetworkOf + ")"
	case s.NetworkMode != "" && slices.Contains(caps.Unsupported, "network_mode"):
		why = "runs with network_mode " + s.NetworkMode
	case len(unsupportedBy(s, caps)) > 0:
		why = "sets " + strings.Join(unsupportedBy(s, caps), ", ") + ", which " + caps.Engine + " can't apply"
	default:
		return nil
	}
	return fmt.Errorf("%s %s, so it can't run on %s (%s)", svc, why, n, caps.Engine)
}

// unsupportedBy is the compose attributes s sets that caps's engine can't
// apply.
func unsupportedBy(s *compose.Service, caps wire.Caps) []string {
	var out []string
	for _, n := range s.Run.Names() {
		if slices.Contains(caps.Unsupported, n) {
			out = append(out, n)
		}
	}
	if slices.Contains(caps.Unsupported, "secrets") {
		for _, kind := range []string{"secret", "config"} {
			if slices.ContainsFunc(s.Secrets, func(sec compose.Secret) bool { return sec.Kind == kind }) {
				out = append(out, kind+"s")
			}
		}
	}
	return out
}

// start builds (if needed) and runs the real container on node n, waits
// until it's ready (a job: until it has finished, saying now and then
// that it still runs), and clears any proxy for it there.
func (c *Controller) start(ctx context.Context, svc, n string) error {
	job := c.proj.Services[svc].IsJob()
	waited, err := c.launch(ctx, svc, n, job)
	if err != nil || waited || !job {
		return err
	}
	return c.waitService(ctx, svc, n)
}

// launch is start. With noWait, on a node that can (wire.FeatWaitService),
// it returns once the container has started, and the caller waits for it
// with WaitService; waited reports whether it waited for it here instead.
func (c *Controller) launch(ctx context.Context, svc, n string, noWait bool) (waited bool, err error) {
	tgt := c.nodeFor(n)
	spec := c.runSpec(svc, n)
	spec.Fingerprint = c.fingerprintOf(svc, spec) // read before the build: a later edit starts it again
	spec.NoWait = noWait                          // after it: how a container starts is no input
	spec, err = c.gateSpec(ctx, n, spec)
	if err != nil {
		return false, err
	}
	if err := ReadSecrets(c.proj.Services[svc], &spec); err != nil {
		return false, err
	}
	built := c.recordBuilt(ctx, svc)
	if s := c.proj.Services[svc]; s.Build != nil {
		c.say(Event{Kind: KindBuild, Service: svc, To: n, Outcome: OutcomeStarted}, "building %s on %s", svc, n)
		if err := c.build(ctx, tgt, s, spec.Image); err != nil {
			return false, fmt.Errorf("build: %w", err)
		}
	}
	if len(spec.Sources) > 0 {
		if err := c.syncSources(ctx, svc, n); err != nil {
			return false, err
		}
	}
	if err := tgt.RunService(ctx, spec); err != nil {
		return false, err
	}
	built()
	c.learnPorts(ctx, n, svc)
	if s := c.proj.Services[svc]; !s.HostNetwork() { // its stand-in here is its name (hostnet.go)
		if err := tgt.RemoveProxy(ctx, wire.Ref{Project: c.id, Service: svc}); err != nil {
			return false, err
		}
	}
	return !spec.NoWait, c.restartSharers(ctx, svc, n)
}

// restartSharers makes again the containers on n that share svc's
// network and run there now: theirs joined the network of svc's old
// container, which went with it, and Docker names it by ID, so a restart
// alone won't find the new one. One not yet running is left to reconcile.
func (c *Controller) restartSharers(ctx context.Context, svc, n string) error {
	for _, f := range c.proj.NetworkSharers(svc) {
		c.mu.RLock()
		running := c.running[slot(n, f)]
		c.mu.RUnlock()
		if !running {
			continue
		}
		if err := c.start(ctx, f, n); err != nil {
			return fmt.Errorf("%s, in %s's new network: %w", f, svc, err)
		}
		c.say(Event{Kind: KindRunning, Service: f, To: n}, "%s is running on %s again, in %s's new network", f, n, svc)
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// hasNamed reports whether s mounts a named volume.
func hasNamed(s *compose.Service) bool {
	for _, v := range s.Volumes {
		if !v.Bind {
			return true
		}
	}
	return false
}
