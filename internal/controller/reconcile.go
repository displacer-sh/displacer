package controller

import (
	"context"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/wire"
)

// A slot is one service's place on one node: "<node>/<service>".
func slot(n, svc string) string { return n + "/" + svc }

func splitSlot(sl string) (n, svc string) {
	n, svc, _ = strings.Cut(sl, "/")
	return n, svc
}

// want is what one slot should hold: the real container, or a proxy to
// instance proj on node target.
type want struct {
	real   bool
	target string // proxy: node to forward to
	proj   string // proxy: instance to reach there
}

func (w want) key() string { return w.target + "|" + w.proj }

// plan is an instance's desired layout.
type plan struct {
	slots     map[string]want
	used      map[string]bool   // nodes running at least one of the instance's services
	placement map[string]string // service -> node, as of planning
}

// reconcile makes the instance's containers match its placements (and, for
// an overlay, its forks). New real containers start before old ones go
// away, and names never stop resolving. Callers hold placeMu.
func (c *Controller) reconcile(ctx context.Context) error {
	c.mu.Lock()
	notes := c.followParents()
	c.mu.Unlock()
	for _, n := range notes {
		c.event("%s", n)
	}
	p := c.plan()
	steps := []func(context.Context, plan) error{
		c.surveyAtUp, // what already runs, and on which ports, before any proxy
		func(ctx context.Context, p plan) error { return c.ensureProxies(ctx, p, true) }, // names resolve first
		c.ensureShared,          // a team's server is in use before what uses it starts
		c.ensureNeededDatabases, // an overlay's databases exist before its services start
		c.adoptAtUp,             // after both: they rewrite services' environments
		c.startReals,
		func(ctx context.Context, p plan) error { return c.ensureProxies(ctx, p, false) }, // slots reals are leaving
		c.removeStaleReals,
		c.releaseNodes,
	}
	for _, step := range steps {
		if err := step(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// plan works out every slot. The instance uses the nodes its own services
// run on (all of a base's, an overlay's forks). On each of them every
// service name exists: the real container where the service runs, else a
// proxy to where it runs: the instance's own node for its services, the
// base's for an overlay's unforked ones.
// A job goes with its parent (jobs.go) even before reconcile has written
// that back, since a move plans before it reconciles.
func (c *Controller) plan() plan {
	var basePlacement map[string]string
	if c.IsOverlay() {
		c.base.mu.RLock()
		basePlacement = make(map[string]string, len(c.base.placement))
		for k, v := range c.base.placement {
			basePlacement[k] = v
		}
		c.base.mu.RUnlock()
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	parent := c.proj.Leader
	own := func(svc string) bool { return !c.IsOverlay() || c.forks[parent(svc)] }
	p := plan{slots: map[string]want{}, used: map[string]bool{}, placement: map[string]string{}}
	for k, v := range c.placement {
		p.placement[k] = v
	}
	for name := range c.proj.Services {
		if pl, ok := c.placement[parent(name)]; ok {
			p.placement[name] = pl
		}
	}
	for name := range c.proj.Services {
		if own(name) {
			p.used[p.placement[name]] = true
		}
	}
	for n := range p.used {
		for name := range c.proj.Services {
			switch {
			case !own(name):
				p.slots[slot(n, name)] = want{target: basePlacement[name], proj: c.base.id}
			case p.placement[name] == n:
				p.slots[slot(n, name)] = want{real: true}
			default:
				p.slots[slot(n, name)] = want{target: p.placement[name], proj: c.id}
			}
		}
	}
	return p
}

// ensureProxies creates the proxies the plan wants and doesn't have yet:
// with onlyEmpty, just in slots holding nothing at all.
// A node that doesn't answer is skipped: its services can't run there now
// either.
func (c *Controller) ensureProxies(ctx context.Context, p plan, onlyEmpty bool) error {
	for _, sl := range sortedKeys(p.slots) {
		if err := c.ensureProxy(ctx, sl, p.slots[sl], onlyEmpty); err != nil {
			return err
		}
	}
	return nil
}

// ensureProxy is ensureProxies for slot sl, which wants w.
func (c *Controller) ensureProxy(ctx context.Context, sl string, w want, onlyEmpty bool) error {
	if w.real {
		return nil
	}
	pl, svc := splitSlot(sl)
	spec := c.proxySpec(svc, w)
	key := proxyKey(w, spec)
	c.mu.RLock()
	empty := !c.running[sl] && c.applied[sl] == ""
	stale := c.applied[sl] != key
	foreign := c.foreign[sl]
	c.mu.RUnlock()
	if !stale || foreign || (onlyEmpty && !empty) || c.skip(pl, nil) {
		return nil
	}
	if err := c.nodeFor(pl).RunProxy(ctx, spec); err != nil {
		if c.skip(pl, err) {
			return nil
		}
		return fmt.Errorf("%s: proxy on %s: %w", svc, pl, err)
	}
	c.mu.Lock()
	c.applied[sl] = key
	c.mu.Unlock()
	return nil
}

// startReals starts the real containers that aren't running yet, in
// dependency order. Starting one removes any proxy in its slot.
func (c *Controller) startReals(ctx context.Context, p plan) error {
	order, err := c.proj.StartOrder()
	if err != nil {
		return err
	}
	for _, svc := range order {
		pl := p.placement[svc]
		sl := slot(pl, svc)
		c.mu.RLock()
		start := p.slots[sl].real && !c.running[sl] && !c.foreign[sl]
		c.mu.RUnlock()
		if !start {
			continue
		}
		c.setBusy(svc, "starting on "+pl)
		err := c.start(ctx, svc, pl)
		c.setBusy(svc, "")
		if err != nil {
			return fmt.Errorf("%s: %w", svc, err)
		}
		c.mu.Lock()
		c.running[sl] = true
		delete(c.applied, sl)
		c.mu.Unlock()
		if err := c.refreshProxies(ctx, p, svc); err != nil { // before what uses it starts
			return err
		}
		if c.proj.Services[svc].IsJob() {
			c.say(Event{Kind: KindRunning, Service: svc, To: pl, Outcome: OutcomeDone}, "%s ran on %s and finished", svc, pl)
		} else {
			c.say(Event{Kind: KindRunning, Service: svc, To: pl}, "%s is running on %s", svc, pl)
		}
	}
	return nil
}

// removeStaleReals removes real containers the plan no longer wants.
// On a node that doesn't answer they're left running until it does
// (Settle).
func (c *Controller) removeStaleReals(ctx context.Context, p plan) error {
	c.mu.RLock()
	var gone []string
	for sl := range c.running {
		if !p.slots[sl].real {
			gone = append(gone, sl)
		}
	}
	c.mu.RUnlock()
	for _, sl := range gone {
		pl, svc := splitSlot(sl)
		if c.skip(pl, nil) {
			continue
		}
		if err := c.nodeFor(pl).RemoveService(ctx, wire.Ref{Project: c.id, Service: svc}); err != nil {
			if c.skip(pl, err) {
				continue
			}
			return fmt.Errorf("%s: remove from %s: %w", svc, pl, err)
		}
		c.mu.Lock()
		delete(c.running, sl)
		c.mu.Unlock()
	}
	return nil
}

// releaseNodes tears the instance down on nodes it no longer uses.
// A node that doesn't answer is torn down by Settle when it does.
func (c *Controller) releaseNodes(ctx context.Context, p plan) error {
	c.mu.RLock()
	var unused []string
	for pl := range c.used {
		if !p.used[pl] {
			unused = append(unused, pl)
		}
	}
	c.mu.RUnlock()
	for _, pl := range unused {
		if c.skip(pl, nil) {
			continue
		}
		if err := c.nodeFor(pl).Teardown(ctx, c.id); err != nil {
			if c.skip(pl, err) {
				continue
			}
			return fmt.Errorf("release %s: %w", pl, err)
		}
		c.mu.Lock()
		for sl := range c.applied {
			if n, _ := splitSlot(sl); n == pl {
				delete(c.applied, sl)
			}
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.used = p.used
	c.mu.Unlock()
	return nil
}
