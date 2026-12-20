package pathsock

import (
	"net/netip"
	"slices"
	"strings"
	"time"
)

// watchEvery is how often the Conn looks for a change in this host's
// addresses: a laptop joining another network.
const watchEvery = 2 * time.Second

// loop runs every tick until the Conn closes: it picks the path, pings
// what is due, runs many-ports punching, and watches for network changes
// and the time to check the NAT again.
func (c *Conn) loop() {
	t := time.NewTicker(tick)
	defer t.Stop()
	lastWatch := time.Now()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		if now.Sub(lastWatch) >= watchEvery {
			lastWatch = now
			if c.networkChanged() {
				c.rebind()
				continue
			}
		}
		c.mu.Lock()
		c.chooseLocked(now)
		c.pingDueLocked(now)
		c.punchLocked(now)
		recheck := now.Sub(c.stun.last) >= stunEvery
		if recheck {
			c.stun.last = now
		}
		c.mu.Unlock()
		if recheck {
			c.wg.Go(c.checkNAT)
		}
		c.notifyPath()
	}
}

// notifyPath tells OnPath when the path changed since it last did.
func (c *Conn) notifyPath() {
	p := c.Path()
	c.mu.Lock()
	changed := p.Direct != c.last.Direct || p.Remote != c.last.Remote
	c.last = p
	c.mu.Unlock()
	if !changed {
		return
	}
	if p.Direct {
		c.cfg.Log.Info("link moved to a direct path", "remote", p.Remote, "rtt", p.RTT, "many_ports", p.ManyPorts)
	}
	if c.cfg.OnPath != nil {
		c.cfg.OnPath(p)
	}
}

// addrsKey is this host's usable addresses in one string, to notice a
// change.
func (c *Conn) addrsKey() string {
	as, err := c.cfg.Net.Addrs()
	if err != nil {
		return ""
	}
	var keep []string
	for _, a := range as {
		if usable(a, c.cfg.Loopback) {
			keep = append(keep, a.String())
		}
	}
	slices.Sort(keep)
	return strings.Join(keep, ",")
}

// networkChanged reports whether this host's addresses changed since the
// last look.
func (c *Conn) networkChanged() bool {
	k := c.addrsKey()
	c.mu.Lock()
	defer c.mu.Unlock()
	if k == c.addrs {
		return false
	}
	c.addrs = k
	return true
}

// rebind starts over on new sockets after a network change: the old ones
// may be bound to an address that's gone, and their NAT mappings with it.
// The relay carries the link meanwhile.
func (c *Conn) rebind() {
	c.cfg.Log.Info("network changed; finding paths again")
	c.mu.Lock()
	for i, s := range c.main {
		if s != nil {
			_ = s.pc.Close()
			c.main[i] = nil
		}
	}
	for _, s := range c.helpers {
		_ = s.pc.Close()
	}
	c.helpers, c.eps, c.punch = nil, nil, punchState{}
	c.active.Store(nil)
	if err := c.openMainLocked(); err != nil {
		c.cfg.Log.Warn("no UDP socket after a network change", "err", err)
	}
	c.rebuildLocked()
	c.burst = time.Now().Add(burstFor)
	c.mu.Unlock()
	c.wg.Go(c.checkNAT)
	c.notifyPath()
}

// Remote is the address the active direct path reaches, if any.
func (c *Conn) Remote() (netip.AddrPort, bool) {
	if e := c.active.Load(); e != nil {
		return e.addr, true
	}
	return netip.AddrPort{}, false
}
