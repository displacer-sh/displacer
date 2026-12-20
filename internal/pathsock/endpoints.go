package pathsock

import (
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Timing of discovery and of the paths in use.
const (
	// tick is how often the Conn looks at its paths.
	tick = 250 * time.Millisecond
	// silentAfter is how long a direct path may go unheard before the
	// link takes the relay. QUIC's keepalives and the active path's pings
	// mean a live path is heard at least every second.
	silentAfter = 2500 * time.Millisecond
	// burstFor is how long every candidate is pinged often after something
	// changed (new candidates, a new key, a lost path).
	burstFor = 10 * time.Second
	// pingActive, pingBurst and pingIdle are how often a candidate is
	// pinged: the one in use, any during a burst, and the rest.
	pingActive = 2 * time.Second
	pingBurst  = 500 * time.Millisecond
	pingIdle   = 15 * time.Second
	// forgetAfter is when a candidate learned from the other end's pings,
	// not from its PathInfo, is forgotten.
	forgetAfter = 2 * time.Minute
	// pingsKept is how many unanswered pings a candidate remembers.
	pingsKept = 16
)

// endpoint is one way to reach the other end: an address, reached from one
// of this end's sockets.
type endpoint struct {
	sock *sock
	addr netip.AddrPort
	// learned says the address came from the other end's ping, not its
	// PathInfo (a peer-reflexive address, or one many-ports punching hit).
	learned bool
	// sprayed says many-ports punching's spray found it.
	sprayed  bool
	lastPing time.Time
	lastPong time.Time
	rtt      time.Duration
	pings    map[tx]time.Time
	heard    atomic.Int64 // UnixNano of the last packet from it
}

func (e *endpoint) lastHeard() time.Time { return time.Unix(0, e.heard.Load()) }

// up reports whether a ping got an answer and the path has been heard
// lately.
func (e *endpoint) up(now time.Time) bool {
	return !e.lastPong.IsZero() && now.Sub(e.lastHeard()) < silentAfter
}

// heard notes a packet from from on s, quickly for the active path.
func (c *Conn) heard(s *sock, from netip.AddrPort) {
	now := time.Now().UnixNano()
	if e := c.active.Load(); e != nil && e.sock == s && e.addr == from {
		e.heard.Store(now)
		return
	}
	c.mu.Lock()
	if e := c.findLocked(s, from); e != nil {
		e.heard.Store(now)
	}
	c.mu.Unlock()
}

// findLocked is the endpoint for addr on s, or nil. c.mu is held.
func (c *Conn) findLocked(s *sock, addr netip.AddrPort) *endpoint {
	for _, e := range c.eps {
		if e.sock == s && e.addr == addr {
			return e
		}
	}
	return nil
}

// ensureLocked returns the endpoint for addr on s, adding it if new.
// c.mu is held.
func (c *Conn) ensureLocked(s *sock, addr netip.AddrPort, learned bool) *endpoint {
	if e := c.findLocked(s, addr); e != nil {
		return e
	}
	e := &endpoint{sock: s, addr: addr, learned: learned, pings: map[tx]time.Time{}}
	c.eps = append(c.eps, e)
	return e
}

// sockFor is the main socket for addr's family. c.mu is held.
func (c *Conn) sockFor(addr netip.Addr) *sock {
	if addr.Is4() {
		return c.main[0]
	}
	return c.main[1]
}

// SetKey sets the key pings are signed with (exported from the link's
// TLS session). Pings start once it's set.
func (c *Conn) SetKey(key []byte) {
	c.mu.Lock()
	c.key = slices.Clone(key)
	c.burst = time.Now().Add(burstFor)
	c.mu.Unlock()
}

// SetPeerInfo takes the other end's candidates and NAT, and starts pinging
// them.
func (c *Conn) SetPeerInfo(in wire.PathInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.peer, c.hasPeer = in, true
	c.rebuildLocked()
	c.burst = time.Now().Add(burstFor)
	c.punch.next = time.Time{}
}

// rebuildLocked makes the endpoints match the other end's candidates,
// keeping learned ones and the active one. c.mu is held.
func (c *Conn) rebuildLocked() {
	want := map[*endpoint]bool{}
	for _, cand := range c.peer.Candidates {
		ap, err := netip.ParseAddrPort(cand.Addr)
		if err != nil {
			continue
		}
		ap = netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
		s := c.sockFor(ap.Addr())
		if s == nil || !usable(ap.Addr(), c.cfg.Loopback) || ap.Port() == 0 {
			continue
		}
		want[c.ensureLocked(s, ap, false)] = true
	}
	active := c.active.Load()
	c.eps = slices.DeleteFunc(c.eps, func(e *endpoint) bool {
		return !want[e] && !e.learned && e != active
	})
}

// Info is this end's PathInfo as the other end was last told it.
func (c *Conn) Info() wire.PathInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.local
}

// PeerInfo is the other end's PathInfo, as it last said.
func (c *Conn) PeerInfo() wire.PathInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peer
}

// Path is the path datagrams take now.
func (c *Conn) Path() Path {
	e := c.active.Load()
	if e == nil {
		return Path{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return Path{Direct: true, Remote: e.addr, RTT: e.rtt, ManyPorts: e.sock.helper || e.sprayed}
}

// pingLocked sends a ping to e. c.mu is held.
func (c *Conn) pingLocked(e *endpoint, now time.Time) {
	if len(c.key) == 0 {
		return
	}
	t := newTx()
	if len(e.pings) >= pingsKept {
		for k := range e.pings {
			delete(e.pings, k)
			break
		}
	}
	e.pings[t] = now
	e.lastPing = now
	_, _ = e.sock.pc.WriteToUDPAddrPort(encode(c.key, message{typ: typePing, tx: t}), e.addr)
}

// handlePath answers a ping and takes a pong.
func (c *Conn) handlePath(s *sock, from netip.AddrPort, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m, err := decode(c.key, b)
	if err != nil {
		return
	}
	now := time.Now()
	switch m.typ {
	case typePing:
		_, _ = s.pc.WriteToUDPAddrPort(encode(c.key, message{typ: typePong, tx: m.tx, seen: from}), from)
		e := c.ensureLocked(s, from, true)
		e.heard.Store(now.UnixNano())
		if now.Sub(e.lastPing) > time.Second {
			c.pingLocked(e, now)
		}
	case typePong:
		e := c.findLocked(s, from)
		var sent time.Time
		if e != nil {
			sent = e.pings[m.tx]
		}
		if sent.IsZero() {
			// A pong to many-ports punching's spray comes from a port
			// nobody knew.
			sent = c.punch.sprayed[m.tx]
			if sent.IsZero() {
				return
			}
			e = c.ensureLocked(s, from, true)
			e.sprayed = true
		}
		delete(e.pings, m.tx)
		e.rtt, e.lastPong = now.Sub(sent), now
		e.heard.Store(now.UnixNano())
		c.chooseLocked(now)
	}
}

// switchMargin is how much faster another direct path must be, besides 30%,
// before the link leaves the one it's on. Round trips on a LAN differ by
// noise.
const switchMargin = 3 * time.Millisecond

// chooseLocked picks the path: the answering direct path with the shortest
// round trip, else the relay. It moves off a path in use only for one at
// least 30% and switchMargin faster, so the link doesn't flap. c.mu is held.
func (c *Conn) chooseLocked(now time.Time) {
	active := c.active.Load()
	if active != nil && (!active.up(now) || !slices.Contains(c.eps, active)) {
		c.cfg.Log.Info("direct path silent; using the relay", "remote", active.addr)
		active = nil
		c.burst = now.Add(burstFor)
	}
	var best *endpoint
	for _, e := range c.eps {
		if e.up(now) && (best == nil || better(e, best)) {
			best = e
		}
	}
	switch {
	case best == nil:
	case active == nil:
		active = best
	case best != active && best.rtt < active.rtt*7/10 && active.rtt-best.rtt > switchMargin:
		active = best
	}
	c.active.Store(active)
}

// better reports whether e is a better path than f: a shorter round trip,
// or the same within 10% and IPv6 or not found by many-ports punching.
func better(e, f *endpoint) bool {
	if e.rtt*10 < f.rtt*9 {
		return true
	}
	if f.rtt*10 < e.rtt*9 {
		return false
	}
	if e.addr.Addr().Is6() != f.addr.Addr().Is6() {
		return e.addr.Addr().Is6()
	}
	return !e.sock.helper && f.sock.helper
}

// pingDueLocked pings each candidate that is due: the active path every
// pingActive, all of them every pingBurst during a burst, the rest every
// pingIdle. It forgets learned candidates long unheard. c.mu is held.
func (c *Conn) pingDueLocked(now time.Time) {
	active := c.active.Load()
	c.eps = slices.DeleteFunc(c.eps, func(e *endpoint) bool {
		return e.learned && e != active && now.Sub(e.lastHeard()) > forgetAfter && now.Sub(e.lastPong) > forgetAfter
	})
	for _, e := range c.eps {
		every := pingIdle
		switch {
		case e == active:
			every = pingActive
		case now.Before(c.burst):
			every = pingBurst
		}
		if now.Sub(e.lastPing) >= every {
			c.pingLocked(e, now)
		}
	}
}
