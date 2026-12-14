package controller

import (
	"context"
	"fmt"
	"slices"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// homeFromTeam is going offline with the team's base: this machine runs
// the person's own base of those services, with a snapshot of main's
// Postgres databases taken from the team's server while it answers
// (teamcopy.go; not with empty), else from this machine's volumes or
// empty ones. The services remember the team's node (Away), so `online`
// joins the team's base again; what was written here stays in this
// machine's volumes. Callers hold no locks.
func (c *Controller) homeFromTeam(ctx context.Context, empty bool) []PlaceResult {
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	on, info := c.TeamBase()
	if c.IsOverlay() || info.Team == "" {
		return nil
	}
	here := c.localName()
	dumps, cleanup, notes := []dump(nil), func() {}, map[string][]string{}
	reach := c.reachable(on)
	if reach && !empty {
		dumps, cleanup, notes = c.dumpMain(ctx, on, info)
	}
	defer cleanup()
	if reach {
		if _, err := c.nodeFor(on).TeamBase(ctx, wire.TeamBaseParams{Project: c.ident.Project, Leave: true}); err != nil {
			c.problem("team base: leaving on %s: %v", on, err)
		}
	}
	c.mu.RLock()
	svcs := sortedKeys(c.teamSvcs)
	c.mu.RUnlock()
	c.leaveTeam()
	c.mu.Lock()
	for _, svc := range svcs {
		c.placement[svc] = here
		c.away[svc] = Away{From: on, Since: time.Now()}
	}
	c.mu.Unlock()
	merge(notes, c.restoreMain(ctx, here, dumps))
	merge(notes, c.notCopied(svcs, dumpNames(dumps)))
	var out []PlaceResult
	for _, svc := range svcs {
		n := notes[svc]
		if len(n) == 0 && c.proj.Services[svc] != nil && c.proj.Services[svc].Database != nil {
			why := "--empty"
			if !reach {
				why = on + " didn't answer"
			}
			n = []string{fmt.Sprintf("%s: your own starts here without main's data (%s): from this machine's volumes, or empty", svc, why)}
		}
		out = append(out, PlaceResult{Service: svc, From: on, To: here,
			Notes: append([]string{fmt.Sprintf("%s: team %s's base stays on %s", svc, info.Team, on)}, n...)})
	}
	c.event("offline: team %s's base stays on %s; running your own base here", info.Team, on)
	if err := c.reconcile(ctx); err != nil {
		c.problem("offline: %v", err)
	}
	_ = c.saveState()
	return out
}

func merge(dst, src map[string][]string) {
	for k, v := range src {
		dst[k] = append(dst[k], v...)
	}
}

func dumpNames(ds []dump) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, d.name)
	}
	return out
}

// returnToTeam is coming back online to the team's base: when a node
// services came home from runs the team's base, the base joins it again
// and what ran here goes (its volumes stay). It reports the services
// that rejoined. Callers hold no locks.
func (c *Controller) returnToTeam(ctx context.Context, away map[string]Away) []PlaceResult {
	if c.IsOverlay() {
		return nil
	}
	var nodes []string
	for _, a := range away {
		if !slices.Contains(nodes, a.From) && c.reachable(a.From) {
			nodes = append(nodes, a.From)
		}
	}
	slices.Sort(nodes)
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	if len(nodes) == 0 || !c.joinTeamBase(ctx, nodes) {
		return nil
	}
	var out []PlaceResult
	c.mu.Lock()
	for svc := range c.teamSvcs {
		if a, ok := c.away[svc]; ok {
			delete(c.away, svc)
			out = append(out, PlaceResult{Service: svc, From: c.localName(), To: a.From,
				Notes: []string{svc + ": back on the team's base; what you wrote offline stays in this machine's volumes"}})
		}
	}
	c.mu.Unlock()
	if err := c.reconcile(ctx); err != nil {
		c.problem("online: %v", err)
	}
	_ = c.saveState()
	return out
}
