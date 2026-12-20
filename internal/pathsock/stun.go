package pathsock

import (
	"net/netip"
	"slices"
	"time"

	"github.com/pion/stun/v4"

	"displacer.sh/displacer/internal/wire"
)

// How a Conn asks STUN where its NAT puts it.
const (
	// stunTries is how many times an unanswered request is sent, stunGap
	// apart.
	stunTries = 3
	stunGap   = 400 * time.Millisecond
	// stunEvery is how often the NAT is checked again when nothing
	// changed.
	stunEvery = 5 * time.Minute
)

// stunState is one round of STUN requests: what was asked of whom, and
// the answers.
type stunState struct {
	asked  map[[stun.TransactionIDSize]byte]stunAsk
	answer map[stunAsk]netip.AddrPort
	last   time.Time
}

// stunAsk is one STUN server asked from one socket.
type stunAsk struct {
	sock   *sock
	server netip.AddrPort
}

// isSTUN reports whether b looks like a STUN message.
func isSTUN(b []byte) bool { return stun.IsMessage(b) }

// handleSTUN takes a STUN answer to one of this Conn's requests.
func (c *Conn) handleSTUN(s *sock, from netip.AddrPort, b []byte) {
	m := &stun.Message{Raw: append([]byte(nil), b...)}
	if m.Decode() != nil || m.Type != stun.BindingSuccess {
		return
	}
	var x stun.XORMappedAddress
	if x.GetFrom(m) != nil {
		return
	}
	ip, ok := netip.AddrFromSlice(x.IP)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	ask, ok := c.stun.asked[m.TransactionID]
	if !ok || ask.sock != s || ask.server != from {
		return
	}
	c.stun.answer[ask] = netip.AddrPortFrom(ip.Unmap(), uint16(x.Port))
}

// checkNAT asks every STUN server from each main socket, then publishes
// what it found. It runs once when the Conn starts; the loop runs it again
// on a network change and every stunEvery.
//
// Config's callbacks are never called with c.mu held: the mesh holds its
// own lock while it asks a Conn about its paths.
func (c *Conn) checkNAT() {
	servers := c.cfg.STUN()
	c.mu.Lock()
	c.stun = stunState{asked: map[[stun.TransactionIDSize]byte]stunAsk{}, answer: map[stunAsk]netip.AddrPort{}, last: time.Now()}
	var asks []stunAsk
	for _, srv := range servers {
		srv = netip.AddrPortFrom(srv.Addr().Unmap(), srv.Port())
		if s := c.sockFor(srv.Addr()); s != nil {
			asks = append(asks, stunAsk{s, srv})
		}
	}
	c.mu.Unlock()
	for try := 0; try < stunTries && len(asks) > 0; try++ {
		for _, a := range asks {
			c.mu.Lock()
			_, done := c.stun.answer[a]
			c.mu.Unlock()
			if done {
				continue
			}
			m := stun.MustBuild(stun.TransactionID, stun.BindingRequest, stun.Fingerprint)
			c.mu.Lock()
			c.stun.asked[m.TransactionID] = a
			c.mu.Unlock()
			_, _ = a.sock.pc.WriteToUDPAddrPort(m.Raw, a.server)
		}
		select {
		case <-time.After(stunGap):
		case <-c.ctx.Done():
			return
		}
	}
	c.publish()
}

// publish works out this end's PathInfo from its sockets, its addresses
// and the STUN answers, and tells OnInfo if it changed.
func (c *Conn) publish() {
	addrs, _ := c.cfg.Net.Addrs()
	c.mu.Lock()
	var info wire.PathInfo
	for i, s := range c.main {
		if s == nil {
			continue
		}
		port := portOf(s.pc)
		for _, a := range addrs {
			if a.Is4() == (i == 0) && usable(a, c.cfg.Loopback) {
				info.Candidates = append(info.Candidates, wire.PathCandidate{
					Addr: netip.AddrPortFrom(a, port).String(), Kind: wire.CandidateLocal})
			}
		}
		var mapped []netip.AddrPort
		for ask, ap := range c.stun.answer {
			if ask.sock == s {
				mapped = append(mapped, ap)
			}
		}
		slices.SortFunc(mapped, func(a, b netip.AddrPort) int { return a.Compare(b) })
		for _, ap := range slices.Compact(slices.Clone(mapped)) {
			if !slices.ContainsFunc(info.Candidates, func(pc wire.PathCandidate) bool { return pc.Addr == ap.String() }) {
				info.Candidates = append(info.Candidates, wire.PathCandidate{Addr: ap.String(), Kind: wire.CandidatePublic})
			}
		}
		if i == 0 {
			info.NAT = classify(port, addrs, mapped)
		}
	}
	changed := !sameInfo(info, c.local)
	c.local = info
	onInfo := c.cfg.OnInfo
	c.mu.Unlock()
	if changed && onInfo != nil {
		onInfo(info)
	}
}

// classify says what kind of NAT a socket bound to port is behind, from
// the addresses STUN servers saw it at and this host's own addresses.
func classify(port uint16, own []netip.Addr, mapped []netip.AddrPort) wire.NATInfo {
	if len(mapped) == 0 {
		return wire.NATInfo{Kind: wire.NATUnknown}
	}
	n := wire.NATInfo{Public: mapped[0].Addr().String(), Answered: len(mapped), Preserves: true}
	same := true
	for _, m := range mapped {
		if m.Port() != port {
			n.Preserves = false
		}
		if m != mapped[0] {
			same = false
		}
	}
	switch {
	case !same:
		n.Kind = wire.NATHard
	case slices.Contains(own, mapped[0].Addr()):
		n.Kind = wire.NATOpen
	case len(mapped) >= 2:
		n.Kind = wire.NATEasy
	default:
		n.Kind = wire.NATUnsure
	}
	return n
}

// sameInfo reports whether two PathInfos say the same.
func sameInfo(a, b wire.PathInfo) bool {
	return a.NAT == b.NAT && slices.Equal(a.Candidates, b.Candidates)
}
