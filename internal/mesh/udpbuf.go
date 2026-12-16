package mesh

import (
	"log/slog"
	"net"
	"sync"
	"sync/atomic"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

// udpBuffer is the socket buffer a hole-punched link's UDP socket asks for.
// Linux's default receive buffer, 208 KiB, drops the bursts a congestion
// window sends at once. At 50 ms of latency a hole-punched link moved 2 to
// 12 MB/s with it and 33 to 60 MB/s with 7 MiB. 7 MiB is what Tailscale and
// quic-go ask for.
const udpBuffer = 7 << 20

// bufferedNet is the network pion/ice opens its sockets on: the standard
// one, with every UDP socket's buffers raised.
type bufferedNet struct {
	*stdnet.Net
	log  *slog.Logger
	warn sync.Once
	got  atomic.Int64 // the receive buffer the newest socket got, as the kernel reports it
}

// newBufferedNet is the standard network with large UDP buffers. Making
// the standard network fails only when listing interfaces does, and ICE
// then reports that itself, so it falls back to an empty one.
func newBufferedNet(log *slog.Logger) *bufferedNet {
	n, err := stdnet.NewNet()
	if err != nil {
		n = &stdnet.Net{}
	}
	return &bufferedNet{Net: n, log: log}
}

// ListenUDP opens a UDP socket as the standard network does, then sizes
// its buffers.
func (n *bufferedNet) ListenUDP(network string, laddr *net.UDPAddr) (transport.UDPConn, error) {
	c, err := net.ListenUDP(network, laddr)
	if err != nil {
		return nil, err
	}
	n.size(c)
	return c, nil
}

// size asks for udpBuffer each way, stepping down where the OS refuses a
// size (macOS errors above kern.ipc.maxsockbuf), and says once if the
// receive buffer ends up much smaller (Linux silently caps it at
// net.core.rmem_max).
func (n *bufferedNet) size(c *net.UDPConn) {
	for b := udpBuffer; b >= 256<<10; b /= 2 {
		if c.SetReadBuffer(b) == nil {
			break
		}
	}
	for b := udpBuffer; b >= 256<<10; b /= 2 {
		if c.SetWriteBuffer(b) == nil {
			break
		}
	}
	got := readBuffer(c)
	n.got.Store(int64(got))
	if got < 0 || got >= udpBuffer/2 {
		return
	}
	n.warn.Do(func() {
		n.log.Warn("UDP receive buffer is small, so hole-punched links will be slower; raise the limit "+
			"(Linux: sysctl -w net.core.rmem_max=7340032 net.core.wmem_max=7340032)",
			"want_bytes", udpBuffer, "got_bytes", got)
	})
}

// UDPBuffer is the receive buffer this node's newest hole-punching socket
// got, as its kernel reports it (Linux reports twice what it grants), or 0
// when it can't tell or hasn't hole punched.
func (m *Mesh) UDPBuffer() int {
	if m.p2p == nil {
		return 0
	}
	return max(int(m.p2p.net.got.Load()), 0)
}
