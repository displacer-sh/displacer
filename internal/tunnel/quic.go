package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// quicALPN names the protocol inside QUIC's TLS. A node that speaks a
// different version fails the handshake instead of misreading streams.
const quicALPN = "displacer-p2p/1"

// The flow-control windows are per stream and per connection, and grow to
// these as a transfer needs them. 8 MiB per stream is 160 MB/s at 50 ms and
// 50 MB/s at 150 ms; the connection's 32 MiB bounds what a link can hold
// for readers that stall.
const (
	quicStreamWindow = 8 << 20
	quicConnWindow   = 32 << 20
	// quicIdleTimeout is how soon a silent path is declared dead, so the
	// link falls back to direct or relayed quickly. Keepalives every
	// quicKeepAlive keep a live path from idling out: five lost in a row
	// isn't loss, it's a path gone (a Wi-Fi change, a NAT mapping dropped).
	// They also bound Peer.Quiet on a live path, which the mesh uses to
	// move new streams to a standby path well before the idle timeout.
	quicIdleTimeout = 5 * time.Second
	quicKeepAlive   = time.Second
	// quicMaxStreams is how many streams may be open at once. yamux has no
	// limit, so this one is generous.
	quicMaxStreams = 1 << 16
)

// quicConfig is the QUIC configuration both sides of a hole-punched link
// use. idle, if set, replaces quicIdleTimeout: a link over the path layer
// (internal/pathsock) moves to the relay by itself when its direct path
// dies, so it gives QUIC longer before the whole connection counts as gone.
// pathMTU turns on path MTU discovery.
//
// Every link sends with BBR. Reno, quic-go's default, takes a lost packet
// as congestion and grows back by one packet a round trip, so a line that
// drops a little UDP (seen at 1-5% on a home line above 150 Mbit/s) held
// downloads near 10 MB/s. BBR paces at the bandwidth it measures instead.
func quicConfig(idle time.Duration, pathMTU bool) *quic.Config {
	if idle == 0 {
		idle = quicIdleTimeout
	}
	return &quic.Config{
		HandshakeIdleTimeout:       handshakeTimeout,
		MaxIdleTimeout:             idle,
		KeepAlivePeriod:            quicKeepAlive,
		MaxIncomingStreams:         quicMaxStreams,
		MaxIncomingUniStreams:      -1,
		MaxStreamReceiveWindow:     quicStreamWindow,
		MaxConnectionReceiveWindow: quicConnWindow,
		// ICE's connection can't set the don't-fragment bit, so a path MTU
		// probe could pass fragmented and pick a size the path drops. The
		// path layer's sockets set it.
		DisablePathMTUDiscovery: !pathMTU,
		CongestionControl:       quic.CongestionControlBBR,
	}
}

// ClientQUIC runs the dialing side of a handshake over QUIC on pc, a
// datagram connection to raddr (a hole-punched ICE pair). The Peer owns pc
// once this returns; on failure the caller closes it.
func ClientQUIC(ctx context.Context, pc net.PacketConn, raddr net.Addr, cfg ClientConfig) (*Peer, error) {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	tr := &quic.Transport{Conn: pc}
	tc := clientTLS(cfg)
	tc.NextProtos = []string{quicALPN}
	qc, err := tr.Dial(ctx, raddr, tc, quicConfig(cfg.QUICIdle, cfg.PathMTU))
	if err != nil {
		_ = tr.Close()
		return nil, quicErr(err)
	}
	fail := func(err error) (*Peer, error) {
		_ = qc.CloseWithError(0, "")
		_ = tr.Close()
		return nil, quicErr(err)
	}
	st, err := qc.OpenStreamSync(ctx)
	if err != nil {
		return fail(err)
	}
	hs := quicStream{st, qc}
	_ = hs.SetDeadline(deadline(ctx))
	reply, err := clientHello(hs, cfg)
	_ = hs.Close()
	if err != nil {
		return fail(err)
	}
	return &Peer{Name: reply.Node, Fingerprint: cfg.Fingerprint, Auth: Auth{STUN: reply.STUN}, Version: reply.Version,
		sess: &quicSession{c: qc, tr: tr}}, nil
}

// ServerQUIC runs the accepting side of a handshake over QUIC on pc.
func ServerQUIC(ctx context.Context, pc net.PacketConn, cfg ServerConfig) (*Peer, error) {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	tr := &quic.Transport{Conn: pc}
	tc := serverTLS(cfg)
	tc.NextProtos = []string{quicALPN}
	ln, err := tr.Listen(tc, quicConfig(cfg.QUICIdle, cfg.PathMTU))
	if err != nil {
		_ = tr.Close()
		return nil, err
	}
	defer func() { _ = ln.Close() }() // the accepted connection outlives the listener
	qc, err := ln.Accept(ctx)
	if err != nil {
		_ = tr.Close()
		return nil, quicErr(err)
	}
	fail := func(err error) (*Peer, error) {
		_ = qc.CloseWithError(0, "")
		_ = tr.Close()
		return nil, quicErr(err)
	}
	certs := qc.ConnectionState().TLS.PeerCertificates
	if len(certs) == 0 {
		return fail(errors.New("no client certificate"))
	}
	fp := Fingerprint(certs[0].Raw)
	st, err := qc.AcceptStream(ctx)
	if err != nil {
		return fail(err)
	}
	hs := quicStream{st, qc}
	_ = hs.SetDeadline(deadline(ctx))
	hello, auth, err := serverHello(hs, cfg, fp)
	if err != nil {
		// Let the reply carrying the reason reach the client first.
		_ = hs.CloseWrite()
		time.Sleep(100 * time.Millisecond)
		return fail(err)
	}
	_ = hs.Close()
	return &Peer{Name: hello.Node, Fingerprint: fp, Auth: auth, Version: hello.Version, sess: &quicSession{c: qc, tr: tr}}, nil
}

// quicErr says plainly when the other side speaks another version: the
// TLS alert no_application_protocol (120), which QUIC reports as crypto
// error 0x100+120, means the ALPNs didn't match.
func quicErr(err error) error {
	var te *quic.TransportError
	if errors.As(err, &te) && te.ErrorCode.IsCryptoError() && te.ErrorCode == quic.TransportErrorCode(0x100+120) {
		return fmt.Errorf("the other node speaks another version of displacer's p2p protocol; every node needs the same build (rebuild and redeploy): %w", err)
	}
	return err
}

// quicSession is a session over one QUIC connection. It counts its own
// streams, since QUIC doesn't.
type quicSession struct {
	c  *quic.Conn
	tr *quic.Transport
	n  counter

	mu sync.Mutex
	// seen is the count of packets received at the last sample, and at
	// when that count last changed.
	seen uint64
	at   time.Time
}

func (s *quicSession) open() (net.Conn, error) {
	ctx, cancel := context.WithTimeout(s.c.Context(), 15*time.Second)
	defer cancel()
	st, err := s.c.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	return s.n.track(quicStream{st, s.c}), nil
}

func (s *quicSession) accept() (net.Conn, error) {
	st, err := s.c.AcceptStream(context.Background())
	if err != nil {
		return nil, err
	}
	return s.n.track(quicStream{st, s.c}), nil
}

// close closes the connection and its transport. The packet connection
// under them stays open: the caller owns it.
func (s *quicSession) close() error {
	err := s.c.CloseWithError(0, "")
	_ = s.tr.Close()
	return err
}

func (s *quicSession) done() <-chan struct{} { return s.c.Context().Done() }

// exportKey derives keying material from the connection's TLS session.
func (s *quicSession) exportKey(label string, n int) ([]byte, error) {
	st := s.c.ConnectionState().TLS
	return st.ExportKeyingMaterial(label, nil, n)
}
func (s *quicSession) streams() int     { return int(s.n.n.Load()) }
func (s *quicSession) remote() net.Addr { return s.c.RemoteAddr() }

// quiet samples the count of packets received: it is the time since a
// sample last saw the count change (or since the first sample).
func (s *quicSession) quiet() time.Duration {
	n := s.c.ConnectionStats().PacketsReceived
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at.IsZero() || n != s.seen {
		s.seen, s.at = n, time.Now()
	}
	return time.Since(s.at)
}

// quicStream is a QUIC stream as a net.Conn. Close ends both directions
// (the other side's writes then fail, as on a reset TCP connection);
// CloseWrite sends only this side's end.
type quicStream struct {
	*quic.Stream
	c *quic.Conn
}

// Close stops reading and ends this side's writes, so the stream is done
// in both directions.
func (s quicStream) Close() error {
	s.CancelRead(0)
	return s.Stream.Close()
}

// CloseWrite ends this side's writes. The other side may still send.
func (s quicStream) CloseWrite() error { return s.Stream.Close() }

// LocalAddr is the connection's local address, since a QUIC stream has
// none of its own.
func (s quicStream) LocalAddr() net.Addr { return s.c.LocalAddr() }

// RemoteAddr is the connection's remote address.
func (s quicStream) RemoteAddr() net.Addr { return s.c.RemoteAddr() }
