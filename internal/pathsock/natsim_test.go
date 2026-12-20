package pathsock

import (
	"context"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"syscall"
	"testing"

	"github.com/pion/stun/v4"

	"displacer.sh/displacer/internal/wire"
)

// A simulated internet for tests: hosts with public addresses or behind
// NATs, and sockets that pass datagrams through them.

// mapping is how a simulated NAT picks an outside port.
type mapping int

const (
	// perSocket keeps one outside port per inside socket (an easy NAT).
	perSocket mapping = iota
	// perDest picks a random outside port per destination (a hard NAT, as
	// an AWS NAT Gateway does).
	perDest
)

type simNAT struct {
	public netip.Addr
	mapping
	// preserve keeps the inside port where it's free, as most home
	// routers do.
	preserve bool
	// out maps an inside socket, and for perDest a destination, to its
	// outside port; in maps an outside port back to the inside socket.
	out map[[2]netip.AddrPort]uint16
	in  map[uint16]netip.AddrPort
	// sent is where each outside port has sent: the filter lets in only
	// what comes from those (address- and port-dependent filtering).
	sent map[uint16]map[netip.AddrPort]bool
}

type simHost struct {
	w   *simWorld
	ip  netip.Addr
	nat *simNAT
}

type simWorld struct {
	mu    sync.Mutex
	conns map[netip.AddrPort]*simConn
	nats  map[netip.Addr]*simNAT
	// drop, if set, loses packets it returns true for.
	drop func(src, dst netip.AddrPort) bool
	// mtu, if set, is the largest datagram the simulated internet carries.
	mtu int
	// largest is the largest datagram sent.
	largest int
}

// setMTU sets the largest datagram the simulated internet carries; 0 is
// any.
func (w *simWorld) setMTU(n int) {
	w.mu.Lock()
	w.mtu = n
	w.mu.Unlock()
}

// largestSent is the largest datagram sent so far.
func (w *simWorld) largestSent() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.largest
}

func newWorld() *simWorld {
	return &simWorld{conns: map[netip.AddrPort]*simConn{}, nats: map[netip.Addr]*simNAT{}}
}

// host adds a host at ip, behind a NAT with address nat and mapping m, or
// public when nat is invalid.
func (w *simWorld) host(ip, nat string, m mapping) *simHost {
	h := &simHost{w: w, ip: netip.MustParseAddr(ip)}
	if nat != "" {
		a := netip.MustParseAddr(nat)
		h.nat = &simNAT{public: a, mapping: m, preserve: m == perSocket, out: map[[2]netip.AddrPort]uint16{},
			in: map[uint16]netip.AddrPort{}, sent: map[uint16]map[netip.AddrPort]bool{}}
		w.nats[a] = h.nat
	}
	return h
}

// setDrop sets the loss function.
func (w *simWorld) setDrop(f func(src, dst netip.AddrPort) bool) {
	w.mu.Lock()
	w.drop = f
	w.mu.Unlock()
}

// rebind makes a NAT forget every mapping, as one that restarted would.
func (n *simNAT) rebind(w *simWorld) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n.out, n.in, n.sent = map[[2]netip.AddrPort]uint16{}, map[uint16]netip.AddrPort{}, map[uint16]map[netip.AddrPort]bool{}
}

func (w *simWorld) send(from netip.AddrPort, h *simHost, to netip.AddrPort, b []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	src := from
	if n := h.nat; n != nil {
		key := [2]netip.AddrPort{from}
		if n.mapping == perDest {
			key[1] = to
		}
		port, ok := n.out[key]
		if !ok {
			if n.mapping == perSocket && n.preserve {
				port = from.Port()
			}
			for port == 0 || n.in[port].IsValid() {
				port = uint16(1024 + rand.IntN(64000))
			}
			n.out[key], n.in[port] = port, from
			n.sent[port] = map[netip.AddrPort]bool{}
		}
		n.sent[port][to] = true
		src = netip.AddrPortFrom(n.public, port)
	}
	w.largest = max(w.largest, len(b))
	if w.drop != nil && w.drop(src, to) || w.mtu > 0 && len(b) > w.mtu {
		return
	}
	dst := to
	if n := w.nats[to.Addr()]; n != nil {
		inside, ok := n.in[to.Port()]
		if !ok || !n.sent[to.Port()][src] {
			return
		}
		dst = inside
	}
	if c := w.conns[dst]; c != nil {
		select {
		case c.ch <- simPacket{src, append([]byte(nil), b...)}:
		default:
		}
	}
}

type simPacket struct {
	from netip.AddrPort
	b    []byte
}

// simConn is a socket on a simulated host.
type simConn struct {
	h      *simHost
	local  netip.AddrPort
	ch     chan simPacket
	done   chan struct{}
	closer sync.Once
}

// ListenUDP opens a socket on the host's address.
func (h *simHost) ListenUDP(network string, laddr netip.AddrPort) (PacketConn, error) {
	if network == "udp6" {
		return nil, &net.OpError{Op: "listen", Net: network, Err: net.UnknownNetworkError("no IPv6 here")}
	}
	h.w.mu.Lock()
	defer h.w.mu.Unlock()
	port := laddr.Port()
	for port == 0 || h.w.conns[netip.AddrPortFrom(h.ip, port)] != nil {
		port = uint16(1024 + rand.IntN(64000))
	}
	c := &simConn{h: h, local: netip.AddrPortFrom(h.ip, port), ch: make(chan simPacket, 4096), done: make(chan struct{})}
	h.w.conns[c.local] = c
	return c, nil
}

// Addrs is the host's one address.
func (h *simHost) Addrs() ([]netip.Addr, error) { return []netip.Addr{h.ip}, nil }

func (c *simConn) ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error) {
	select {
	case p := <-c.ch:
		return copy(b, p.b), p.from, nil
	case <-c.done:
		return 0, netip.AddrPort{}, net.ErrClosed
	}
}

func (c *simConn) WriteToUDPAddrPort(b []byte, to netip.AddrPort) (int, error) {
	select {
	case <-c.done:
		return 0, net.ErrClosed
	default:
	}
	c.h.w.send(c.local, c.h, to, b)
	return len(b), nil
}

func (c *simConn) LocalAddr() net.Addr { return net.UDPAddrFromAddrPort(c.local) }

// SyscallConn makes the Conn set don't-fragment on the socket, which the
// simulation then honours by dropping datagrams over its mtu.
func (c *simConn) SyscallConn() (syscall.RawConn, error) { return rawConn{}, nil }

func (c *simConn) Close() error {
	c.closer.Do(func() {
		close(c.done)
		c.h.w.mu.Lock()
		delete(c.h.w.conns, c.local)
		c.h.w.mu.Unlock()
	})
	return nil
}

// stunServer answers STUN on a public host until the test ends, and
// returns its address.
func (w *simWorld) stunServer(t *testing.T, ip string, port uint16) netip.AddrPort {
	t.Helper()
	h := w.host(ip, "", perSocket)
	pc, err := h.ListenUDP("udp4", netip.AddrPortFrom(h.ip, port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFromUDPAddrPort(buf)
			if err != nil {
				return
			}
			req := &stun.Message{Raw: append([]byte(nil), buf[:n]...)}
			if req.Decode() != nil || req.Type != stun.BindingRequest {
				continue
			}
			res := stun.MustBuild(stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess,
				&stun.XORMappedAddress{IP: from.Addr().AsSlice(), Port: int(from.Port())}, stun.Fingerprint)
			_, _ = pc.WriteToUDPAddrPort(res.Raw, from)
		}
	}()
	return netip.AddrPortFrom(h.ip, port)
}

// pair makes a Conn on each of two hosts, joined by a relay, with their
// PathInfos passed to each other and a shared key, as a link's control
// stream and TLS session would. Either relay end is closed by closing the
// Conns.
func pair(t *testing.T, a, b *simHost, stunSrv ...netip.AddrPort) (*Conn, *Conn) {
	t.Helper()
	return pairWith(t, a, b, nil, stunSrv...)
}

// pairWith is pair, with edit applied to each end's Config (the end's
// index, 0 or 1, is passed too).
func pairWith(t *testing.T, a, b *simHost, edit func(int, *Config), stunSrv ...netip.AddrPort) (*Conn, *Conn) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var ca, cb *Conn
	var mu sync.Mutex
	mk := func(i int, h *simHost, other func() *Conn) *Conn {
		cfg := Config{Net: h, Log: testLog(t),
			STUN: func() []netip.AddrPort { return stunSrv },
			OnInfo: func(in wire.PathInfo) {
				go func() {
					mu.Lock()
					o := other()
					mu.Unlock()
					if o != nil {
						o.SetPeerInfo(in)
					}
				}()
			}}
		if edit != nil {
			edit(i, &cfg)
		}
		c, err := New(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	mu.Lock()
	ca = mk(0, a, func() *Conn { return cb })
	cb = mk(1, b, func() *Conn { return ca })
	mu.Unlock()
	ra, rb := net.Pipe()
	ca.SetRelay(ra)
	cb.SetRelay(rb)
	key := []byte("a key both ends exported from TLS")
	ca.SetKey(key)
	cb.SetKey(key)
	// The other end's info may have been published before both existed.
	if in := ca.Info(); len(in.Candidates) > 0 {
		cb.SetPeerInfo(in)
	}
	if in := cb.Info(); len(in.Candidates) > 0 {
		ca.SetPeerInfo(in)
	}
	return ca, cb
}
