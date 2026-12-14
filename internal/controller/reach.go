package controller

import (
	"context"
	"errors"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// probeTimeout is how long a server has to answer before going home treats
// it as gone. A link can look up for a while after the network went away.
const probeTimeout = 4 * time.Second

// reachable reports whether node n can be asked to do something now.
func (c *Controller) reachable(n string) bool {
	if n == c.localName() {
		return true
	}
	c.mu.RLock()
	down := c.down[n]
	c.mu.RUnlock()
	return !down && c.nodes.Info(n).Connected
}

// owe notes that node n missed changes this instance made while it was
// unreachable; Settle makes them when it is back.
func (c *Controller) owe(n string) {
	c.mu.Lock()
	if !c.owed[n] {
		c.owed[n] = true
		c.mu.Unlock()
		c.event("%s is unreachable: it will be tidied when it is back", n)
		return
	}
	c.mu.Unlock()
}

// skip reports whether work on node n should wait for it: it is unreachable,
// or the call just failed because it is. Either way it is owed.
func (c *Controller) skip(n string, err error) bool {
	if err == nil && c.reachable(n) {
		return false
	}
	if err != nil && !errors.Is(err, ErrNotConnected) {
		return false
	}
	c.owe(n)
	return true
}

// probe asks every node the instance uses or is placed on whether it is
// there, and marks those that don't answer in time as down.
func (c *Controller) probe(ctx context.Context) []string {
	var gone []string
	for _, n := range c.knownNodes() {
		if n == c.localName() {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, probeTimeout)
		_, err := c.nodeFor(n).Status(pctx, c.id)
		cancel()
		c.mu.Lock()
		if err != nil {
			c.down[n] = true
			gone = append(gone, n)
		} else {
			delete(c.down, n)
		}
		c.mu.Unlock()
	}
	return gone
}

// Settle makes the changes node n missed while it was unreachable: it
// removes what the instance left running there and brings the rest in line.
// Volumes stay: they are data. The daemon calls it when n links up again.
func (c *Controller) Settle(ctx context.Context, n string) {
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	c.mu.Lock()
	delete(c.down, n)
	owed := c.owed[n]
	delete(c.owed, n)
	c.mu.Unlock()
	if !owed {
		return
	}
	p := c.plan()
	if err := c.sweep(ctx, n, p); err != nil {
		c.problem("tidying %s: %v", n, err)
		c.owe(n)
		return
	}
	if err := c.reconcile(ctx); err != nil {
		c.problem("tidying %s: %v", n, err)
		return
	}
	c.event("%s is back: tidied what this instance left there", n)
	_ = c.saveState()
}

// sweep removes the instance's containers on n that the plan doesn't want
// there, whether or not this run of the daemon started them.
func (c *Controller) sweep(ctx context.Context, n string, p plan) error {
	if !p.used[n] {
		if err := c.nodeFor(n).Teardown(ctx, c.id); err != nil {
			return err
		}
		c.mu.Lock()
		for sl := range c.running {
			if node, _ := splitSlot(sl); node == n {
				delete(c.running, sl)
			}
		}
		for sl := range c.applied {
			if node, _ := splitSlot(sl); node == n {
				delete(c.applied, sl)
			}
		}
		delete(c.used, n)
		c.mu.Unlock()
		return nil
	}
	cs, err := c.nodeFor(n).Status(ctx, c.id)
	if err != nil {
		return err
	}
	for _, s := range cs {
		sl := slot(n, s.Service)
		if s.Role == "service" && !p.slots[sl].real {
			if err := c.nodeFor(n).RemoveService(ctx, wire.Ref{Project: c.id, Service: s.Service}); err != nil {
				return err
			}
			c.mu.Lock()
			delete(c.running, sl)
			c.mu.Unlock()
		}
	}
	return nil
}

// Owed is the unreachable nodes this instance has changes for.
func (c *Controller) Owed() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return sortedKeys(c.owed)
}
