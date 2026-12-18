package controller

import (
	"context"
	"fmt"
	"slices"

	"golang.org/x/sync/errgroup"

	"displacer.sh/displacer/internal/wire"
)

// startConcurrency is how many services startReals starts at once: their
// pulls and builds run side by side, but not all of a large project's.
const startConcurrency = 4

// startGate is one service's way through startReals: started closes once
// its container has started and its proxies elsewhere point at it, ready
// once it is ready (a job: once it has finished).
type startGate struct{ started, ready chan struct{} }

// startReals starts the real containers that aren't running yet, the way
// compose does: each as soon as what it depends on is far enough along,
// several at once. A dependency is far enough along once it has started;
// for depends_on's service_healthy, once it is ready; for a job
// (service_completed_successfully), once it has finished. Everything
// started is then waited for, so a service that exits fails up, as one
// still unhealthy at the end of its wait does unless leaveUnhealthy keeps
// it. Starting one removes any proxy in its slot, and makes its proxies on
// other nodes again before anything that depends on it starts.
// After a failure nothing more starts, starts under way finish, and the
// waits stop.
func (c *Controller) startReals(ctx context.Context, p plan) error {
	order, err := c.proj.StartOrder() // it refuses a cycle, which would wait forever
	if err != nil {
		return err
	}
	gates := map[string]*startGate{}
	var todo []string
	c.mu.RLock()
	for _, svc := range order {
		sl := slot(p.placement[svc], svc)
		if p.slots[sl].real && !c.running[sl] && !c.foreign[sl] {
			gates[svc] = &startGate{started: make(chan struct{}), ready: make(chan struct{})}
			todo = append(todo, svc)
		}
	}
	c.mu.RUnlock()
	g, gctx := errgroup.WithContext(ctx)
	turns := make(chan struct{}, startConcurrency)
	for _, svc := range todo {
		g.Go(func() error { return c.startReal(ctx, gctx, p, svc, gates, turns) })
	}
	return g.Wait()
}

// startReal is startReals for svc, taking a turn to start. It starts with
// ctx, so a start under way finishes when another service fails, and
// waits with gctx, which ends then.
func (c *Controller) startReal(ctx, gctx context.Context, p plan, svc string, gates map[string]*startGate, turns chan struct{}) error {
	for _, d := range c.proj.Services[svc].DependsOn {
		if err := waitGate(gctx, c.dependencyGate(svc, d, gates)); err != nil {
			return err
		}
	}
	select {
	case turns <- struct{}{}:
	case <-gctx.Done():
		return gctx.Err()
	}
	pl := p.placement[svc]
	sl := slot(pl, svc)
	c.setBusy(svc, "starting on "+pl)
	defer c.setBusy(svc, "")
	waited, err := c.launch(ctx, svc, pl, true)
	<-turns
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
	close(gates[svc].started)
	if !waited {
		err := c.nodeFor(pl).WaitService(gctx, wire.Ref{Project: c.id, Service: svc})
		if err != nil && !c.leaveUnhealthy(svc, err) {
			return fmt.Errorf("%s: %w", svc, err)
		}
		if err != nil {
			close(gates[svc].ready)
			c.say(Event{Kind: KindRunning, Service: svc, To: pl, Outcome: OutcomeFailed},
				"warning: %s is left running on %s: %v, and nothing depends on it with service_healthy", svc, pl, err)
			return nil
		}
	}
	close(gates[svc].ready)
	if c.proj.Services[svc].IsJob() {
		c.say(Event{Kind: KindRunning, Service: svc, To: pl, Outcome: OutcomeDone}, "%s ran on %s and finished", svc, pl)
	} else {
		c.say(Event{Kind: KindRunning, Service: svc, To: pl}, "%s is running on %s", svc, pl)
	}
	return nil
}

// dependencyGate is what svc waits for of its dependency d: d's ready for
// service_healthy and for a job, else its started. It's nil for a d this
// pass doesn't start, which runs already (or is the base's, for an
// overlay).
func (c *Controller) dependencyGate(svc, d string, gates map[string]*startGate) chan struct{} {
	g := gates[d]
	switch {
	case g == nil:
		return nil
	case slices.Contains(c.proj.Services[svc].Healthy, d), slices.Contains(c.proj.Services[d].JobFor, svc):
		return g.ready
	default:
		return g.started
	}
}

// leaveUnhealthy reports whether svc, whose wait failed with err, stays
// running instead of failing: in up, as compose up without --wait leaves
// it, when it's running but unhealthy and no service depends on it with
// service_healthy. A move or a sync still fails, and goes back.
func (c *Controller) leaveUnhealthy(svc string, err error) bool {
	if !c.atUp || !wire.IsUnhealthy(err) {
		return false
	}
	for _, s := range c.proj.Services {
		if slices.Contains(s.Healthy, svc) {
			return false
		}
	}
	return true
}

// waitGate waits for ch to close; a nil ch is open already.
func waitGate(ctx context.Context, ch chan struct{}) error {
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
