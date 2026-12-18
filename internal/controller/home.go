package controller

import (
	"context"
	"fmt"
	"sort"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Going home. A laptop leaves its servers behind: on a plane, on a train,
// anywhere without a network. `displacer offline` brings an instance's services
// to this machine. A server that answers gives them up with their data (an
// ordinary move); one that doesn't is left as it is, and the services start
// here on this machine's copy of their volumes, or empty ones. Either way
// each service remembers where it came from (Away), so `displacer online` sends
// it back, and what a server that went quiet still holds is cleaned up when
// it answers again (Settle). Nothing on a server is ever deleted for being
// left behind: its volumes are old data, not garbage.

// Away is where a service was before it came home.
type Away struct {
	From  string    `json:"from"`
	Since time.Time `json:"since"`
	// Left is the volumes it left on From without copying them: From
	// didn't answer. They hold older data than this machine's now.
	Left []string `json:"left,omitempty"`
}

// HomeResult is what going home (or back) did, service by service.
type HomeResult struct {
	Instance string        `json:"instance"`
	Moved    []PlaceResult `json:"moved,omitempty"`
	Failed   []HomeFailure `json:"failed,omitempty"`
	// Unreachable is the servers that didn't answer.
	Unreachable []string `json:"unreachable,omitempty"`
}

// HomeFailure is a service that didn't move, and why.
type HomeFailure struct {
	Service string `json:"service"`
	Error   string `json:"error"`
}

// Home brings every service the instance runs to this machine: with its
// data from servers that answer, without it from those that don't.
func (c *Controller) Home(ctx context.Context) HomeResult {
	return c.HomeWith(ctx, HomeOptions{})
}

// HomeOptions changes how Home brings services here.
type HomeOptions struct {
	// Empty: leaving a team's base, don't copy main's databases; the
	// person's own start from this machine's volumes or empty.
	Empty bool `json:"empty,omitempty"`
	// Scope is which of a project's instances go: HomeBase, HomeWorktree
	// (the base and the instance asked from) or HomeAll, the default.
	Scope string `json:"scope,omitempty"`
}

// The scopes of going home: which of a project's instances come here.
const (
	HomeBase     = "base"
	HomeWorktree = "worktree"
	HomeAll      = "all"
)

// HomeWith is Home with options.
func (c *Controller) HomeWith(ctx context.Context, o HomeOptions) HomeResult {
	res := HomeResult{Instance: c.id, Unreachable: c.probe(ctx)}
	res.Moved = c.homeFromTeam(ctx, o.Empty)
	here := c.localName()
	order, err := c.proj.StartOrder()
	if err != nil {
		order = c.proj.SortedNames()
	}
	for _, svc := range order {
		from := c.placementOf(svc)
		if from == here || !c.forked(svc) {
			continue
		}
		if c.proj.Services[svc].HostNetwork() { // it moves only when shifted (hostnet.go)
			c.event("%s stays on %s: it runs with host networking, so it moves only when you shift it", svc, from)
			continue
		}
		if err := c.validate(ctx, svc, here); err != nil {
			res.Failed = append(res.Failed, HomeFailure{Service: svc, Error: err.Error()})
			continue
		}
		pr, err := c.place(ctx, svc, here, PlaceOptions{KeepAside: true, home: true})
		if err != nil {
			res.Failed = append(res.Failed, HomeFailure{Service: svc, Error: err.Error()})
			continue
		}
		res.Moved = append(res.Moved, pr)
	}
	if len(res.Moved) > 0 && !c.IsOverlay() {
		c.retargetOverlays(ctx)
	}
	return res
}

// Return sends every service that came home back where it came from. A
// server that still doesn't answer keeps its services here.
func (c *Controller) Return(ctx context.Context) HomeResult {
	res := HomeResult{Instance: c.id, Unreachable: c.probe(ctx)}
	c.mu.RLock()
	away := make(map[string]Away, len(c.away))
	for k, v := range c.away {
		away[k] = v
	}
	c.mu.RUnlock()
	res.Moved = c.returnToTeam(ctx, away)
	for _, pr := range res.Moved {
		delete(away, pr.Service)
	}
	order, err := c.proj.StartOrder()
	if err != nil {
		order = c.proj.SortedNames()
	}
	for _, svc := range order {
		a, ok := away[svc]
		if !ok || c.placementOf(svc) == a.From {
			continue
		}
		if !c.reachable(a.From) {
			res.Failed = append(res.Failed, HomeFailure{Service: svc, Error: a.From + " is still unreachable"})
			continue
		}
		pr, err := c.place(ctx, svc, a.From, PlaceOptions{KeepAside: true})
		if err != nil {
			res.Failed = append(res.Failed, HomeFailure{Service: svc, Error: err.Error()})
			continue
		}
		res.Moved = append(res.Moved, pr)
	}
	if len(res.Moved) > 0 && !c.IsOverlay() {
		c.retargetOverlays(ctx)
	}
	return res
}

// placeAway moves svc off node `from`, which doesn't answer, to `to`: its
// volumes can't come, so it uses to's own copy of each, or an empty one,
// and the ones on `from` are noted as left there. Callers hold placeMu.
func (c *Controller) placeAway(ctx context.Context, res PlaceResult, svc, from, to string) (PlaceResult, error) {
	names, _ := c.movableVolumes(svc)
	if len(names) > 0 {
		info, err := c.nodeFor(to).Volumes(ctx, wire.VolumesParams{Project: c.id, Volumes: names})
		have := map[string]bool{}
		if err == nil {
			for _, v := range info.Volumes {
				have[v.Name] = v.Exists && !v.Empty
			}
		}
		for _, v := range names {
			if have[v] {
				res.Notes = append(res.Notes, fmt.Sprintf("%s: %s didn't answer, so this uses %s's own copy of %s, which may be older; %s keeps its copy", svc, from, to, v, from))
			} else {
				res.Notes = append(res.Notes, fmt.Sprintf("%s: %s didn't answer, so %s starts empty on %s; its data is safe on %s", svc, from, v, to, from))
			}
		}
	}
	c.event("%s: %s doesn't answer; starting it on %s without its data", svc, from, to)
	c.mu.Lock()
	c.placement[svc] = to
	a := c.away[svc]
	if a.From == "" {
		a = Away{From: from, Since: time.Now()}
	}
	if a.From == from {
		a.Left = mergeNames(a.Left, names)
	}
	c.away[svc] = a
	c.mu.Unlock()
	if err := c.reconcile(ctx); err != nil {
		c.mu.Lock()
		c.placement[svc] = from
		c.mu.Unlock()
		c.say(Event{Service: svc, Outcome: OutcomeFailed, Error: err.Error()}, "%s: failed: %v", svc, err)
		return res, err
	}
	return res, c.saveState()
}

// noteMoved updates where svc came from after it moved from `from` to `to`
// with its data: going home here it remembers `from`; going back to where
// it came from it forgets.
func (c *Controller) noteMoved(from, to, svc string, home bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.away[svc]
	switch {
	case ok && to == a.From:
		delete(c.away, svc)
	case !ok && home && to == c.localName() && from != to:
		c.away[svc] = Away{From: from, Since: time.Now()}
	}
}

// AwayFrom is where each service that came home came from.
func (c *Controller) AwayFrom() map[string]Away {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make(map[string]Away, len(c.away))
	for k, v := range c.away {
		out[k] = v
	}
	return out
}

func mergeNames(a, b []string) []string {
	set := map[string]bool{}
	for _, s := range append(append([]string{}, a...), b...) {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// homeAtUp is going home for an instance that isn't running yet (Deps.Home):
// each service placed on a server that doesn't answer starts here instead,
// on this machine's copy of its volumes or empty ones. Callers hold placeMu.
// The server is marked down and owed, so whatever the service left there
// goes when it answers.
func (c *Controller) homeAtUp(ctx context.Context) {
	here := c.localName()
	gone := map[string]bool{}
	for _, svc := range c.proj.SortedNames() {
		n := c.placementOf(svc)
		if n == here || !c.forked(svc) {
			continue
		}
		if _, checked := gone[n]; !checked {
			ectx, cancel := context.WithTimeout(ctx, probeTimeout)
			gone[n] = c.nodes.Ensure(ectx, n) != nil
			cancel()
		}
		if !gone[n] {
			continue
		}
		names, _ := c.movableVolumes(svc)
		c.mu.Lock()
		c.placement[svc] = here
		c.down[n], c.owed[n] = true, true
		if a, ok := c.away[svc]; !ok || a.From != n {
			c.away[svc] = Away{From: n, Since: time.Now(), Left: names}
		} else {
			a.Left = mergeNames(a.Left, names)
			c.away[svc] = a
		}
		c.mu.Unlock()
		c.event("%s: %s doesn't answer; starting it on %s without its data", svc, n, here)
	}
}

// CameHome is what started here instead of on its server when the instance
// came up (Deps.Home): one result per service.
func (c *Controller) CameHome() []PlaceResult {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []PlaceResult
	for _, svc := range sortedKeys(c.away) {
		a := c.away[svc]
		if c.placement[svc] != c.localName() || !c.down[a.From] {
			continue
		}
		pr := PlaceResult{Service: svc, From: a.From, To: c.localName()}
		for _, v := range a.Left {
			pr.Notes = append(pr.Notes, fmt.Sprintf("%s: %s didn't answer; %s is this machine's copy or empty; its data is safe on %s", svc, a.From, v, a.From))
		}
		out = append(out, pr)
	}
	return out
}
