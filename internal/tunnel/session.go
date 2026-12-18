package tunnel

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"
)

// session is what a Peer runs streams over: yamux over TLS (direct and
// relayed links) or a QUIC connection (hole-punched links). Every stream is
// a net.Conn whose Close ends both directions and whose CloseWrite ends
// only this side's.
type session interface {
	open() (net.Conn, error)
	accept() (net.Conn, error)
	close() error
	done() <-chan struct{}
	streams() int
	remote() net.Addr
	// quiet is how long the session has heard nothing from the other
	// node, or 0 if it can't tell.
	quiet() time.Duration
}

// closeWriter is a stream that can half-close.
type closeWriter interface{ CloseWrite() error }

// yamuxWindow is the most a yamux stream may have in flight unacknowledged:
// yamux's own default, kept on purpose. It caps one stream at 256 KiB per
// round trip (4 MB/s at 50 ms; 25 MB/s with 2 MiB). But every stream of a
// session shares one TCP connection, so the window is also a queue other
// streams wait behind, and it drains at whatever the link manages. On a
// lossy link (50 ms, 1% loss) an echo behind a download waited 1.8 s at
// 256 KiB and 3.6-4 s at 2 MiB; on a 150 ms, 0.5% loss link a 1 MiB or
// bigger window drained so slowly that a write blocked past yamux's 10 s
// ConnectionWriteTimeout and the whole session died. The yamux paths are
// direct links, mostly a LAN or VPC
// where 256 KiB is plenty, and relays, the fallback on networks that block
// UDP: there a link that stays up beats bulk speed. Bulk across the
// internet goes hole-punched, over QUIC.
const yamuxWindow = 256 << 10

// yamuxConfig is the yamux configuration both sides of a direct or relayed
// link use: keepalives on, logging off and the window above. A stream may
// stay half-closed as long as its other side keeps answering: a build sends
// its context, closes its side and waits for the build, which can take far
// longer than yamux's default of 5 minutes before it resets the stream.
// Both sides always close their streams, and keepalives end a session whose
// other side is gone.
func yamuxConfig() *yamux.Config {
	c := yamux.DefaultConfig()
	c.LogOutput = io.Discard
	c.EnableKeepAlive = true
	c.KeepAliveInterval = 10 * time.Second
	c.StreamOpenTimeout = 15 * time.Second
	c.StreamCloseTimeout = 0
	c.MaxStreamWindowSize = yamuxWindow
	return c
}

// yamuxSession is a session over a yamux session.
type yamuxSession struct{ s *yamux.Session }

func (y yamuxSession) open() (net.Conn, error) {
	st, err := y.s.OpenStream()
	if err != nil {
		return nil, err
	}
	return yamuxStream{st}, nil
}

func (y yamuxSession) accept() (net.Conn, error) {
	st, err := y.s.AcceptStream()
	if err != nil {
		return nil, err
	}
	return yamuxStream{st}, nil
}

func (y yamuxSession) close() error          { return y.s.Close() }
func (y yamuxSession) done() <-chan struct{} { return y.s.CloseChan() }
func (y yamuxSession) streams() int          { return y.s.NumStreams() }
func (y yamuxSession) remote() net.Addr      { return y.s.RemoteAddr() }

// quiet is 0: yamux's own keepalive notices a dead connection.
func (y yamuxSession) quiet() time.Duration { return 0 }

// yamuxStream adapts a yamux stream so Pipe can half-close it. A yamux
// stream's Close is itself a half-close: the other side may still send
// until it closes too.
type yamuxStream struct{ *yamux.Stream }

// CloseWrite is the stream's Close, which only ends this side's writes.
func (s yamuxStream) CloseWrite() error { return s.Close() }

// counter counts a session's open streams, for sessions (QUIC) that
// don't count them themselves.
type counter struct{ n atomic.Int64 }

// track counts c until its first Close.
func (k *counter) track(c net.Conn) net.Conn {
	k.n.Add(1)
	return &counted{Conn: c, k: k}
}

// counted is a stream a counter tracks.
type counted struct {
	net.Conn
	k    *counter
	once sync.Once
}

// Close stops counting the stream, once, and closes it.
func (c *counted) Close() error {
	c.once.Do(func() { c.k.n.Add(-1) })
	return c.Conn.Close()
}

// CloseWrite half-closes the stream if it can, and does nothing if not.
func (c *counted) CloseWrite() error {
	if cw, ok := c.Conn.(closeWriter); ok {
		return cw.CloseWrite()
	}
	return nil
}
