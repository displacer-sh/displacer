package mesh

import (
	"net"
	"time"

	"github.com/pion/ice/v4"
)

// icePacketConn makes the pair ICE selected the net.PacketConn QUIC runs
// on. Every datagram goes to, and comes from, the one remote; ICE's own
// STUN traffic (consent checks) is filtered out underneath.
type icePacketConn struct{ c *ice.Conn }

func (p icePacketConn) ReadFrom(b []byte) (int, net.Addr, error) {
	n, err := p.c.Read(b)
	return n, p.c.RemoteAddr(), err
}

func (p icePacketConn) WriteTo(b []byte, _ net.Addr) (int, error) { return p.c.Write(b) }
func (p icePacketConn) Close() error                              { return p.c.Close() }
func (p icePacketConn) LocalAddr() net.Addr                       { return p.c.LocalAddr() }
func (p icePacketConn) SetDeadline(t time.Time) error             { return p.c.SetDeadline(t) }
func (p icePacketConn) SetReadDeadline(t time.Time) error         { return p.c.SetReadDeadline(t) }
func (p icePacketConn) SetWriteDeadline(t time.Time) error        { return p.c.SetWriteDeadline(t) }

// SetReadBuffer and SetWriteBuffer tell quic-go the buffers are handled:
// bufferedNet sized the sockets underneath when ICE opened them.
func (icePacketConn) SetReadBuffer(int) error  { return nil }
func (icePacketConn) SetWriteBuffer(int) error { return nil }
