package pathsock

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// PeerAddr is the one remote address QUIC sees: the other node, whichever
// path reaches it. It's a documentation address, never sent anywhere.
var PeerAddr net.Addr = &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 1}

// inQueue is how many datagrams may wait for QUIC to read them.
const inQueue = 2048

// Config is how a Conn finds paths.
type Config struct {
	// Net is where sockets open; System{} if nil.
	Net Network
	// STUN lists the STUN servers to ask, each time the Conn checks its
	// NAT (the hubs this node is joined to).
	STUN func() []netip.AddrPort
	// Loopback offers and tries loopback addresses, for tests.
	Loopback bool
	// OnInfo is called with this end's PathInfo whenever it changes, for
	// the caller to send to the other end.
	OnInfo func(wire.PathInfo)
	// OnPath is called when the link moves to another path.
	OnPath func(Path)
	Log    *slog.Logger
}

// Path is the path a link's datagrams take now.
type Path struct {
	// Direct says they go over UDP straight to the other node, at Remote.
	// Otherwise they go through the relay.
	Direct bool
	Remote netip.AddrPort
	// RTT is the last round trip a ping measured on a direct path.
	RTT time.Duration
	// ManyPorts says many-ports punching found the path.
	ManyPorts bool
}

// Conn is a link's path layer: a net.PacketConn to one peer, PeerAddr,
// over whichever path reaches it best. Its methods are safe for concurrent
// use.
type Conn struct {
	cfg    Config
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	in     chan []byte
	rd     deadline

	// active is the direct path in use, or nil for the relay. relay is
	// the relayed stream, if any. Both are read without mu on every packet.
	active atomic.Pointer[endpoint]
	relay  atomic.Pointer[relayPath]

	mu      sync.Mutex
	key     []byte
	main    [2]*sock // the IPv4 and IPv6 sockets, either of which may be nil
	helpers []*sock  // many-ports punching's extra sockets
	eps     []*endpoint
	local   wire.PathInfo
	peer    wire.PathInfo
	hasPeer bool
	burst   time.Time // ping every candidate often until then
	stun    stunState
	punch   punchState
	addrs   []netip.Addr // this host's usable addresses when last looked at, sorted
	last    Path         // the path OnPath was last told about
}

// sock is one UDP socket.
type sock struct {
	pc     PacketConn
	v6     bool
	helper bool
	df     bool // its datagrams carry the don't-fragment bit
}

// New opens a Conn's sockets and starts looking for paths. Until a relay is
// given (SetRelay) or a direct path answers, datagrams written are dropped.
// Close stops it.
func New(ctx context.Context, cfg Config) (*Conn, error) {
	if cfg.Net == nil {
		cfg.Net = System{}
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.STUN == nil {
		cfg.STUN = func() []netip.AddrPort { return nil }
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &Conn{cfg: cfg, ctx: ctx, cancel: cancel, in: make(chan []byte, inQueue)}
	c.rd.init()
	c.mu.Lock()
	err := c.openMainLocked()
	c.addrs, _ = c.hostAddrs()
	c.mu.Unlock()
	if err != nil {
		cancel()
		return nil, err
	}
	c.wg.Go(c.loop)
	c.wg.Go(c.checkNAT)
	return c, nil
}

// openMainLocked opens the IPv4 and IPv6 sockets. Either may fail; both
// failing is an error. c.mu is held.
func (c *Conn) openMainLocked() error {
	var errs []error
	for i, nw := range []string{"udp4", "udp6"} {
		unspec := netip.IPv4Unspecified()
		if i == 1 {
			unspec = netip.IPv6Unspecified()
		}
		pc, err := c.cfg.Net.ListenUDP(nw, netip.AddrPortFrom(unspec, 0))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		c.main[i] = c.startSock(pc, i == 1, false)
	}
	if c.main[0] == nil && c.main[1] == nil {
		return errors.Join(errs...)
	}
	return nil
}

// startSock starts reading a socket. c.mu is held, or c isn't shared yet.
func (c *Conn) startSock(pc PacketConn, v6, helper bool) *sock {
	s := &sock{pc: pc, v6: v6, helper: helper}
	if sc, ok := pc.(interface {
		SyscallConn() (syscall.RawConn, error)
	}); ok {
		if rc, err := sc.SyscallConn(); err == nil {
			s.df = setDontFragment(rc) == nil
		}
	}
	c.wg.Go(func() { c.readSock(s) })
	return s
}

// readSock reads a socket until it's closed.
func (c *Conn) readSock(s *sock) {
	buf := make([]byte, maxDatagram)
	for {
		n, from, err := s.pc.ReadFromUDPAddrPort(buf)
		if err != nil {
			if c.ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		from = netip.AddrPortFrom(from.Addr().Unmap(), from.Port())
		b := buf[:n]
		switch {
		case isPath(b):
			c.handlePath(s, from, b)
		case isSTUN(b):
			c.handleSTUN(s, from, b)
		default:
			c.heard(s, from)
			c.deliver(append([]byte(nil), b...))
		}
	}
}

// deliver hands a datagram to QUIC, or drops it if QUIC is behind.
func (c *Conn) deliver(b []byte) {
	select {
	case c.in <- b:
	default:
	}
}

// SetRelay makes c the relayed path, closing any earlier one. c carries
// datagrams framed (see relayPath). The Conn owns c from here on.
func (c *Conn) SetRelay(rc net.Conn) {
	r := newRelayPath(rc, c.deliver, func(r *relayPath) {
		if c.relay.CompareAndSwap(r, nil) {
			c.cfg.Log.Debug("relayed path ended")
		}
	})
	if old := c.relay.Swap(r); old != nil {
		old.close()
	}
	if c.ctx.Err() != nil {
		r.close()
	}
}

// Relayed reports whether a relayed path is up.
func (c *Conn) Relayed() bool { return c.relay.Load() != nil }

// ReadFrom returns the next datagram from the peer, from any path.
func (c *Conn) ReadFrom(b []byte) (int, net.Addr, error) {
	select {
	case p := <-c.in:
		return copy(b, p), PeerAddr, nil
	case <-c.rd.wait():
		return 0, nil, errTimeout
	case <-c.ctx.Done():
		return 0, nil, net.ErrClosed
	}
}

// WriteTo sends a datagram to the peer over the best path. A datagram with
// no path to take is dropped, as a network would; QUIC resends it.
func (c *Conn) WriteTo(b []byte, _ net.Addr) (int, error) {
	if c.ctx.Err() != nil {
		return 0, net.ErrClosed
	}
	if e := c.active.Load(); e != nil {
		_, err := e.sock.pc.WriteToUDPAddrPort(b, e.addr)
		if err == nil || tooBig(err) {
			// A datagram too big for the direct path is dropped, as the
			// network would drop it: sent over the relay instead, it would
			// tell QUIC's path MTU discovery the direct path carries it.
			return len(b), nil
		}
	}
	if r := c.relay.Load(); r != nil {
		r.send(append([]byte(nil), b...))
	}
	return len(b), nil
}

// Close closes every socket and the relayed path, and waits for the Conn's
// goroutines.
func (c *Conn) Close() error {
	c.cancel()
	c.mu.Lock()
	for _, s := range c.main {
		if s != nil {
			_ = s.pc.Close()
		}
	}
	for _, s := range c.helpers {
		_ = s.pc.Close()
	}
	c.helpers = nil
	c.mu.Unlock()
	if r := c.relay.Swap(nil); r != nil {
		r.close()
	}
	c.wg.Wait()
	return nil
}

// LocalAddr is the IPv4 socket's address, or the IPv6 one's.
func (c *Conn) LocalAddr() net.Addr {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range c.main {
		if s != nil {
			return s.pc.LocalAddr()
		}
	}
	return &net.UDPAddr{}
}

// SetDeadline sets the read deadline. Writes never block.
func (c *Conn) SetDeadline(t time.Time) error { return c.SetReadDeadline(t) }

// SetReadDeadline makes ReadFrom give up at t.
func (c *Conn) SetReadDeadline(t time.Time) error { c.rd.set(t); return nil }

// SetWriteDeadline does nothing: writes never block.
func (c *Conn) SetWriteDeadline(time.Time) error { return nil }

// SetReadBuffer and SetWriteBuffer tell quic-go the buffers are handled:
// the Network sized the sockets.
func (c *Conn) SetReadBuffer(int) error  { return nil }
func (c *Conn) SetWriteBuffer(int) error { return nil }

// errTimeout is a read past its deadline.
var errTimeout = timeoutError{}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

// deadline is a read deadline that a waiting read notices.
type deadline struct {
	mu sync.Mutex
	t  *time.Timer
	ch chan struct{}
}

func (d *deadline) init() { d.ch = make(chan struct{}) }

func (d *deadline) set(t time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.t != nil {
		d.t.Stop()
		d.t = nil
	}
	select {
	case <-d.ch:
		d.ch = make(chan struct{})
	default:
	}
	if t.IsZero() {
		return
	}
	ch := d.ch
	if dur := time.Until(t); dur <= 0 {
		close(ch)
	} else {
		d.t = time.AfterFunc(dur, func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			select {
			case <-ch:
			default:
				close(ch)
			}
		})
	}
}

func (d *deadline) wait() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ch
}
