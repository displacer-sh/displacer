package pathsock

import (
	"math/rand/v2"
	"net/netip"
	"slices"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Many-ports punching, for one end behind a NAT that maps each destination
// to its own random port while the other end's NAT keeps one port per
// socket (or it has none). The hard end opens helperCount sockets and
// pings the easy end's public address from each. The easy end pings random
// ports of the hard end's address at sprayRate. Each spray ping hits one
// of the hard end's open mappings with a chance of helperCount in 64,512,
// so after 1,024 pings (10 s) the chance of a hit is 98%. The first ping
// that gets through has opened both NATs for that pair of ports, and its
// pong makes the path.
const (
	helperCount = 256
	sprayRate   = 100 // pings a second
	punchFor    = 20 * time.Second
	// punchAfter is how long plain pings get first after a burst starts.
	punchAfter = 3 * time.Second
	// punchRetry is the first wait before punching again after a try found
	// nothing; it doubles each time up to punchRetryMax.
	punchRetry    = 2 * time.Minute
	punchRetryMax = 16 * time.Minute
)

// Roles in many-ports punching.
const (
	roleNone  = iota
	roleHard  // open many sockets and ping the other end from each
	roleSpray // ping random ports of the other end
)

// punchState is one end's many-ports punching.
type punchState struct {
	role    int
	until   time.Time
	target  netip.AddrPort // hard: the easy end's public address; spray: the hard end's address
	sprayed map[tx]time.Time
	next    time.Time
	wait    time.Duration
	kept    bool // the last try left helper sockets open
}

// hardness ranks how hard a NAT is to reach from outside: -1 unknown, 0 one
// mapping per socket (or none), 1 a NAT that didn't keep the port and
// might map per destination, 2 one that does.
func hardness(n wire.NATInfo) int {
	switch n.Kind {
	case wire.NATOpen, wire.NATEasy:
		return 0
	case wire.NATUnsure:
		if n.Preserves {
			return 0
		}
		return 1
	case wire.NATHard:
		return 2
	}
	return -1
}

// punchRole is this end's part in many-ports punching, from both ends'
// NATs: only when one end is easy and the other harder.
func punchRole(local, peer wire.NATInfo) int {
	l, p := hardness(local), hardness(peer)
	switch {
	case l < 0 || p < 0:
		return roleNone
	case l > 0 && p == 0:
		return roleHard
	case l == 0 && p > 0:
		return roleSpray
	}
	return roleNone
}

// peerPublic is the other end's public IPv4 address and port, from its
// PathInfo.
func peerPublic(in wire.PathInfo) (netip.AddrPort, bool) {
	for _, cand := range in.Candidates {
		ap, err := netip.ParseAddrPort(cand.Addr)
		if err == nil && cand.Kind == wire.CandidatePublic && ap.Addr().Unmap().Is4() {
			return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()), true
		}
	}
	return netip.AddrPort{}, false
}

// punchLocked starts, runs and ends many-ports punching. It starts when
// the link is relayed, both ends are known, plain pings have had
// punchAfter, and the two NATs call for it. c.mu is held.
func (c *Conn) punchLocked(now time.Time) {
	p := &c.punch
	if p.role != roleNone {
		if c.active.Load() != nil || now.After(p.until) {
			c.endPunchLocked(now)
			return
		}
		c.punchStepLocked()
		return
	}
	if p.kept {
		c.dropHelpersLocked(now)
	}
	if c.active.Load() != nil || !c.hasPeer || len(c.key) == 0 || now.Before(p.next) ||
		now.Before(c.burst.Add(punchAfter-burstFor)) || c.main[0] == nil {
		return
	}
	role := punchRole(c.local.NAT, c.peer.NAT)
	pub, ok := peerPublic(c.peer)
	if role == roleNone || !ok {
		return
	}
	p.role, p.until, p.sprayed = role, now.Add(punchFor), map[tx]time.Time{}
	if role == roleHard {
		p.target = pub
		for range helperCount {
			pc, err := c.cfg.Net.ListenUDP("udp4", netip.AddrPortFrom(netip.IPv4Unspecified(), 0))
			if err != nil {
				break
			}
			c.helpers = append(c.helpers, c.startSock(pc, false, true))
		}
		c.cfg.Log.Info("many-ports punching: pinging the other end from many ports", "sockets", len(c.helpers), "to", pub)
	} else {
		p.target = netip.AddrPortFrom(pub.Addr(), 0)
		c.cfg.Log.Info("many-ports punching: pinging random ports of the other end", "addr", pub.Addr())
	}
}

// punchStepLocked sends one tick's pings. c.mu is held.
func (c *Conn) punchStepLocked() {
	p := &c.punch
	now := time.Now()
	if p.role == roleHard {
		for _, s := range c.helpers {
			e := c.ensureLocked(s, p.target, true)
			if now.Sub(e.lastPing) >= tick {
				c.pingLocked(e, now)
			}
		}
		return
	}
	n := sprayRate * int(tick) / int(time.Second)
	for range n {
		t := newTx()
		p.sprayed[t] = now
		to := netip.AddrPortFrom(p.target.Addr(), uint16(1024+rand.IntN(65536-1024)))
		_, _ = c.main[0].pc.WriteToUDPAddrPort(encode(c.key, message{typ: typePing, tx: t}), to)
	}
}

// endPunchLocked ends a try: it closes the helper sockets neither end uses,
// and sets when to try again. c.mu is held.
func (c *Conn) endPunchLocked(now time.Time) {
	p := &c.punch
	found := c.active.Load() != nil
	c.dropHelpersLocked(now)
	switch {
	case found:
		p.wait = 0
	case p.wait == 0:
		p.wait = punchRetry
	default:
		p.wait = min(2*p.wait, punchRetryMax)
	}
	p.next = now.Add(p.wait)
	if !found {
		c.cfg.Log.Info("many-ports punching found no path; staying relayed", "retry_in", p.wait)
	}
	p.role, p.sprayed = roleNone, nil
}

// dropHelpersLocked closes the helper sockets neither end uses and forgets
// their endpoints. A try can find several paths at once, and the other end
// may take a different one from this end's. It only takes a path whose
// helper answered its ping, so a helper that has heard from the other end
// stays open until it has been silent for forgetAfter. c.mu is held.
func (c *Conn) dropHelpersLocked(now time.Time) {
	keep := map[*sock]bool{}
	if a := c.active.Load(); a != nil {
		keep[a.sock] = true
	}
	for _, e := range c.eps {
		if now.Sub(e.lastHeard()) <= forgetAfter {
			keep[e.sock] = true
		}
	}
	c.eps = slices.DeleteFunc(c.eps, func(e *endpoint) bool { return e.sock.helper && !keep[e.sock] })
	c.helpers = slices.DeleteFunc(c.helpers, func(s *sock) bool {
		if keep[s] {
			return false
		}
		_ = s.pc.Close()
		return true
	})
	c.punch.kept = len(c.helpers) > 0
}
