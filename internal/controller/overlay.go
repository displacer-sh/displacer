package controller

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"
)

// An overlay runs only the services its worktree forks. Every other name
// resolves to the base: on each node the overlay uses, a proxy holds that
// name and forwards to the node where the base runs the service. When the
// base moves a service it re-plans its overlays, which retargets those
// proxies in place.
//
// The overlay uses only the nodes its forked services run on; a node with
// no forked service has no caller that could need the overlay's names.

func (c *Controller) isForked(svc string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.forks[svc]
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Fork makes the overlay run its own copy of svc, built from this worktree,
// on node pl ("" means the remote node, or this machine if it bind-mounts
// host paths, the remote can't run it or there is no remote).
func (c *Controller) Fork(ctx context.Context, svc, pl string) (PlaceResult, error) {
	if !c.IsOverlay() {
		return PlaceResult{}, errors.New("this is the base; only worktree overlays fork services")
	}
	s := c.proj.Services[svc]
	if s == nil {
		return PlaceResult{}, fmt.Errorf("unknown service %q", svc)
	}
	var err error
	if pl == "" {
		pl, err = c.defaultPlacement(ctx, svc)
	} else {
		pl, err = c.resolve(pl)
	}
	if err != nil {
		return PlaceResult{}, err
	}
	if err := c.validate(ctx, svc, pl); err != nil {
		return PlaceResult{}, err
	}
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	t0 := time.Now()
	c.mu.Lock()
	was := c.forks[svc]
	c.forks[svc] = true
	delete(c.pinned, svc)
	c.placement[svc] = pl
	c.mu.Unlock()
	ch := Change{Kind: ChangeFork, Service: svc, To: pl, Outcome: OutcomeStarted}
	c.changed(ch, "%s: forking onto %s", svc, pl)
	if err := c.reconcile(ctx); err != nil {
		ch.Outcome, ch.Error = OutcomeFailed, err.Error()
		c.changed(ch, "%s: fork failed: %v", svc, err)
		if !was {
			c.mu.Lock()
			delete(c.forks, svc)
			c.mu.Unlock()
			_ = c.reconcile(ctx)
		}
		return PlaceResult{}, err
	}
	c.refreshRoutes()
	c.RefreshEnv(ctx)
	res := PlaceResult{Service: svc, From: "base", To: pl, Duration: time.Since(t0).Round(time.Millisecond).String()}
	if len(s.Volumes) > 0 {
		res.Notes = append(res.Notes, svc+" has volumes; the fork starts with its own empty volumes, not the base's data")
	}
	c.mu.RLock()
	sharers := c.databaseSharers(nil)
	c.mu.RUnlock()
	for _, u := range sortedKeys(sharers) {
		res.Notes = append(res.Notes, fmt.Sprintf("%s %s but still uses the base's; `displacer sync` forks it too", u, sharers[u]))
	}
	ch.Outcome, ch.Duration = OutcomeDone, res.Duration
	c.changed(ch, "%s: forked on %s (%s)", svc, pl, res.Duration)
	return res, c.saveState()
}

// Unfork drops the overlay's copy of svc; the name resolves to the base again.
// It pins svc, so sync leaves it with the base.
func (c *Controller) Unfork(ctx context.Context, svc string) error {
	if !c.IsOverlay() {
		return errors.New("this is the base; only worktree overlays fork services")
	}
	if c.base.proj.Services[svc] == nil {
		return fmt.Errorf("the base has no %s, so the overlay must run its own", svc)
	}
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	c.mu.Lock()
	if !c.forks[svc] {
		c.mu.Unlock()
		return fmt.Errorf("%s isn't forked", svc)
	}
	delete(c.forks, svc)
	delete(c.built, svc)
	c.pinned[svc] = true
	c.mu.Unlock()
	if err := c.reconcile(ctx); err != nil {
		return err
	}
	c.refreshRoutes()
	c.RefreshEnv(ctx)
	c.changed(Change{Kind: ChangeUnfork, Service: svc, Outcome: OutcomeDone}, "%s: unforked; using the base's", svc)
	return c.saveState()
}
