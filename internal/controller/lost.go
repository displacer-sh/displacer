package controller

import (
	"context"

	"displacer.sh/displacer/internal/wire"
)

// forgetLost drops what the instance remembers making but Docker no
// longer has: a proxy or a service container someone removed by hand. The
// steps after it then make them again, so a reconcile (up, a move) puts
// back what's missing instead of trusting its own record. Docker is the
// state, so this asks each node rather than keeping a watch.
// A node that doesn't answer is skipped. Team services and shared servers
// are someone else's containers and are left alone.
func (c *Controller) forgetLost(ctx context.Context, p plan) error {
	if c.adopting {
		return nil // up surveys and adopts what's there itself
	}
	for _, n := range sortedKeys(c.lostCandidates(p)) {
		have, err := c.nodeFor(n).Status(ctx, c.id)
		if err != nil {
			if !c.skip(n, err) {
				c.log.Warn("check for lost containers", "node", n, "err", err)
			}
			continue
		}
		c.forgetMissing(n, p, have)
	}
	return nil
}

// lostCandidates are the nodes holding a slot the instance remembers
// making: a started real container or a proxy.
func (c *Controller) lostCandidates(p plan) map[string]bool {
	nodes := map[string]bool{}
	c.mu.RLock()
	for sl := range p.slots {
		if c.running[sl] || c.applied[sl] != "" {
			n, _ := splitSlot(sl)
			nodes[n] = true
		}
	}
	c.mu.RUnlock()
	for n := range nodes {
		if c.skip(n, nil) { // it takes c.mu
			delete(nodes, n)
		}
	}
	return nodes
}

// forgetMissing is forgetLost for node n, which reported have.
func (c *Controller) forgetMissing(n string, p plan, have []wire.ContainerState) {
	present := map[string]bool{}
	for _, x := range have {
		present[x.Service+"/"+x.Role] = true
	}
	shared := c.sharedTeams()
	var gone []string
	c.mu.Lock()
	for sl, w := range p.slots {
		pn, svc := splitSlot(sl)
		if pn != n || c.foreign[sl] {
			continue
		}
		if c.applied[sl] != "" && w.proxied() && !present[svc+"/proxy"] {
			delete(c.applied, sl)
			gone = append(gone, svc+"'s proxy")
		}
		if c.running[sl] && w.real && !present[svc+"/service"] && !c.teamSvcs[svc] && !shared[svc] {
			delete(c.running, sl)
			gone = append(gone, svc)
		}
	}
	c.mu.Unlock()
	for _, g := range gone {
		c.event("%s on %s was removed outside displacer; making it again", g, n)
	}
}

// sharedTeams are the services this instance uses a team's shared server
// for: those containers are the team's, not the instance's.
func (c *Controller) sharedTeams() map[string]bool {
	out := map[string]bool{}
	c.sharedMu.Lock()
	defer c.sharedMu.Unlock()
	for svc, sh := range c.shared {
		if sh.Team != "" {
			out[svc] = true
		}
	}
	return out
}
