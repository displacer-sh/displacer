package controller

import (
	"context"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"displacer.sh/displacer/internal/hold"
	"displacer.sh/displacer/internal/wire"
)

// moveWithData moves svc and its volumes (m): image ready on the target,
// then a pause in which callers wait (held proxies and routes) while the
// source stops, the volumes copy and the target starts. Every proxy and
// route holds before the source stops, and the connections they let
// through just before finish first, so none reaches the old copy as it
// stops. Until the target
// is ready the source volumes are untouched, and any failure puts the
// service back where it was. Callers hold placeMu.
// Every node the move's plan uses is marked used, so going back releases
// what the move set up there. The target's proxies come first, so its names
// resolve. Once the service runs on the target it may have taken writes
// there, so a later failure doesn't go back: it keeps the source's volumes
// and says so.
func (c *Controller) moveWithData(ctx context.Context, res PlaceResult, m *volumeMove) (PlaceResult, error) {
	svc, from, to := m.svc, m.from, m.to
	ch := Change{Kind: ChangeMove, Service: svc, From: from, To: to, Outcome: OutcomeStarted}
	if len(m.volumes) == 0 { // a host-networked service (hostnet.go)
		c.changed(ch, "%s: moving to %s; it pauses while it stops on %s, since it runs with host networking", svc, to, from)
	} else {
		c.changed(ch, "%s: moving to %s with its data: %d volume(s), %s; it pauses while they copy",
			svc, to, len(m.volumes), HumanBytes(m.total()))
	}
	if err := c.prepareImage(ctx, svc, to); err != nil {
		ch.Outcome, ch.Step, ch.Error = OutcomeFailed, "image", err.Error()
		c.changed(ch, "%s: failed before stopping it: %v", svc, err)
		return res, err
	}

	before := c.plan()
	c.hold(svc)
	c.mu.Lock()
	c.placement[svc] = to
	c.mu.Unlock()
	c.setBusy(svc, "moving to "+to)
	defer c.setBusy(svc, "")
	c.holdProxies(ctx, before, svc, to)
	p := c.plan()
	c.mu.Lock()
	for n := range p.used {
		c.used[n] = true
	}
	c.mu.Unlock()

	var copied int64
	stage, err := "proxies", c.ensureProxies(ctx, p, true)
	paused := time.Now()
	if err == nil {
		stage, err = c.pauseAndCopy(ctx, p, m, &copied)
	}
	if err == nil {
		stage, err = "start", c.reconcile(ctx)
	}
	c.mu.RLock()
	started := c.running[slot(to, svc)]
	c.mu.RUnlock()
	if err != nil && !started {
		c.rollback(ctx, m, stage, err)
		return res, err
	}
	res.Paused = time.Since(paused).Round(time.Millisecond).String()
	res.Copied = copied
	c.release(ctx, svc)
	if err != nil {
		c.say(Event{Service: svc, To: to, Outcome: OutcomeFailed, Error: err.Error()},
			"%s: running on %s, but: %v; the volumes on %s are kept", svc, to, err, from)
		return res, err
	}
	res.Notes = append(res.Notes, c.removeVolumes(ctx, from, m.volumes)...)
	ch.Outcome = OutcomeDone
	if len(m.volumes) == 0 {
		c.changed(ch, "%s: moved; paused %s", svc, res.Paused)
	} else {
		c.changed(ch, "%s: moved with %s of data; paused %s", svc, HumanBytes(copied), res.Paused)
	}
	return res, c.saveState()
}

// pauseAndCopy stops svc on the source, points every proxy for it at the
// target with hold set (the slot it leaves gets one too), and copies the
// volumes. The source node lets svc shut down (its stop_signal, then up to
// its stop_grace_period) before removing it, so the copy is of files it
// closed, not of a crash; callers wait through that too, and the pause
// says so. It says which stage failed.
func (c *Controller) pauseAndCopy(ctx context.Context, p plan, m *volumeMove, copied *int64) (string, error) {
	if err := c.nodeFor(m.from).RemoveService(ctx, wire.Ref{Project: c.id, Service: m.svc}); err != nil {
		return "stop", fmt.Errorf("stop on %s: %w", m.from, err)
	}
	c.mu.Lock()
	delete(c.running, slot(m.from, m.svc))
	c.mu.Unlock()
	if err := c.ensureProxies(ctx, p, false); err != nil {
		return "proxies", err
	}
	n, err := c.copyVolumes(ctx, m)
	*copied = n
	if err != nil {
		return "copy", err
	}
	return "", nil
}

// rollback puts a service whose move failed before it was ready on the
// target back on the source, with the data it left there, and removes the
// target's partial copies.
func (c *Controller) rollback(ctx context.Context, m *volumeMove, stage string, cause error) {
	// The move may have failed because ctx ended; the undo must still run.
	ctx = context.WithoutCancel(ctx)
	c.changed(Change{Kind: ChangeMove, Service: m.svc, From: m.from, To: m.to, Outcome: OutcomeFailed, Step: stage,
		Error: cause.Error()},
		"%s: move failed (%s): %v; going back to %s", m.svc, stage, cause, m.from)
	if err := c.nodeFor(m.to).RemoveService(ctx, wire.Ref{Project: c.id, Service: m.svc}); err != nil {
		c.say(Event{Service: m.svc, To: m.to, Outcome: OutcomeFailed, Error: err.Error()}, "%s: removing it from %s: %v", m.svc, m.to, err)
	}
	for _, n := range c.removeLeftovers(ctx, m.to, m.volumes) {
		c.event("%s: %s", m.svc, n)
	}
	c.mu.Lock()
	c.placement[m.svc] = m.from
	delete(c.running, slot(m.to, m.svc))
	c.mu.Unlock()
	if err := c.retrying(ctx, func() error { return c.reconcile(ctx) }); err != nil {
		c.say(Event{Service: m.svc, To: m.from, Outcome: OutcomeFailed, Error: err.Error()}, "%s: restoring it on %s: %v", m.svc, m.from, err)
	}
	c.release(ctx, m.svc)
}

// prepareImage gets svc's image onto node n before the pause: pulled, or
// built there.
func (c *Controller) prepareImage(ctx context.Context, svc, n string) error {
	s := c.proj.Services[svc]
	tag := c.imageTag(s)
	ready := n != c.localName() && c.readyImages(ctx, svc, n)
	if s.Build != nil {
		c.say(Event{Kind: KindBuild, Service: svc, To: n, Outcome: OutcomeStarted}, "building %s on %s", svc, n)
		return c.build(ctx, c.nodeFor(n), s, tag)
	}
	if ready {
		return nil
	}
	return c.nodeFor(n).EnsureImage(ctx, tag)
}

// gate is svc's host routes' gate, made on first use.
func (c *Controller) gate(svc string) *hold.Gate {
	c.mu.Lock()
	defer c.mu.Unlock()
	g := c.gates[svc]
	if g == nil {
		g = &hold.Gate{}
		c.gates[svc] = g
	}
	return g
}

// hold makes new connections to svc wait instead of failing: proxies
// created or retargeted from now on carry Hold, and host routes wait for
// release.
func (c *Controller) hold(svc string) { c.gate(svc).Hold() }

// holdProxies holds svc's proxies that plan p (the layout before the
// move) has made, pointing where they point now, and waits for the
// connections they and the host routes let through just before to
// finish. Then the old copy can stop without cutting anyone off. The
// proxy on node to is left as it is: the service's start there replaces
// it, which cuts what it holds. It is best effort: a proxy that can't
// hold is said and the move goes on.
func (c *Controller) holdProxies(ctx context.Context, p plan, svc, to string) {
	var wg sync.WaitGroup
	wg.Go(func() { c.gate(svc).Drain(ctx) })
	for sl, w := range p.slots {
		n, s := splitSlot(sl)
		c.mu.RLock()
		made := c.applied[sl] != ""
		c.mu.RUnlock()
		if s != svc || n == to || !w.proxied() || !made || c.skip(n, nil) {
			continue
		}
		wg.Go(func() {
			if err := c.nodeFor(n).RunProxy(ctx, c.proxySpec(svc, w)); err != nil {
				c.event("%s: holding its proxy on %s: %v", svc, n, err)
			}
		})
	}
	wg.Wait()
}

// release ends a hold: waiting host routes dial, a few at a time, and
// proxies for svc are told to stop holding.
func (c *Controller) release(ctx context.Context, svc string) {
	g := c.gate(svc)
	if !g.Holding() {
		return
	}
	g.Release()
	p := c.plan()
	for _, sl := range sortedKeys(p.slots) {
		w := p.slots[sl]
		n, s := splitSlot(sl)
		if s != svc || !w.proxied() {
			continue
		}
		if err := c.nodeFor(n).RunProxy(ctx, c.proxySpec(svc, w)); err != nil {
			c.event("%s: releasing its proxy on %s: %v", svc, n, err)
		}
	}
}

// passedConn is a connection a gate let through, which tells the gate
// when it closes.
type passedConn struct {
	net.Conn
	once sync.Once
	done func()
}

func (c *passedConn) Close() error {
	c.once.Do(c.done)
	return c.Conn.Close()
}

// CloseWrite passes a caller's hang-up on, as the connection under it does.
func (c *passedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

// removeLeftovers removes a failed move's partial copies from node n. The
// copy may have failed on the sending side while the receiving side still
// holds the volume, so a refusal is tried again for up to leftoverWait.
// One that still can't go is remembered as displacer's own (leftovers),
// so the next move there clears it rather than refusing, taking it for
// data someone put there.
func (c *Controller) removeLeftovers(ctx context.Context, n string, volumes []string) []string {
	var notes []string
	for _, v := range volumes {
		err := c.retrying(ctx, func() error {
			return c.nodeFor(n).RemoveVolume(ctx, wire.VolumeParams{Project: c.id, Volume: v})
		})
		if err != nil {
			notes = append(notes, fmt.Sprintf("couldn't remove volume %s from %s yet: %v; the next move there clears it", v, n, err))
			c.mu.Lock()
			if !slices.Contains(c.leftovers[n], v) {
				c.leftovers[n] = append(c.leftovers[n], v)
			}
			c.mu.Unlock()
		}
	}
	if len(notes) > 0 {
		if err := c.saveState(); err != nil {
			notes = append(notes, fmt.Sprintf("couldn't save state: %v", err))
		}
	}
	return notes
}

// clearLeftovers removes the partial copies failed moves left on node n,
// before a move there checks n for data of its own. They're displacer's
// own, so they go without asking; one that can't go stops the move.
func (c *Controller) clearLeftovers(ctx context.Context, n string) error {
	c.mu.RLock()
	vs := slices.Clone(c.leftovers[n])
	c.mu.RUnlock()
	if len(vs) == 0 {
		return nil
	}
	for _, v := range vs {
		err := c.nodeFor(n).RemoveVolume(ctx, wire.VolumeParams{Project: c.id, Volume: v})
		if err != nil { // one already gone is no error
			return fmt.Errorf("clear the partial copy of %s a failed move left on %s: %w", v, n, err)
		}
		c.event("removed the partial copy of %s a failed move left on %s", v, n)
		c.mu.Lock()
		c.leftovers[n] = slices.DeleteFunc(c.leftovers[n], func(x string) bool { return x == v })
		if len(c.leftovers[n]) == 0 {
			delete(c.leftovers, n)
		}
		c.mu.Unlock()
	}
	return c.saveState()
}

// retrying runs f until it succeeds or leftoverWait has passed, a second
// apart (or a tenth of the wait, when that is shorter).
func (c *Controller) retrying(ctx context.Context, f func() error) error {
	every := min(time.Second, c.leftoverWait/10)
	deadline := time.Now().Add(c.leftoverWait)
	for {
		err := f()
		if err == nil || time.Now().Add(every).After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(every):
		}
	}
}
