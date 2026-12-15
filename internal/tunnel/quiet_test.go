package tunnel

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// cutConn is a datagram connection that silently drops every packet both
// ways once cut, like a path that died.
type cutConn struct {
	net.PacketConn
	cut atomic.Bool
}

func (c *cutConn) WriteTo(b []byte, a net.Addr) (int, error) {
	if c.cut.Load() {
		return len(b), nil
	}
	return c.PacketConn.WriteTo(b, a)
}

func (c *cutConn) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		n, a, err := c.PacketConn.ReadFrom(b)
		if err != nil || !c.cut.Load() {
			return n, a, err
		}
	}
}

// A live QUIC session hears keepalives about every second, so it never
// grows quiet; once the path is cut it does.
func TestPeerQuiet_QUICPathCut_GrowsQuiet(t *testing.T) {
	server, client := newID(t), newID(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	spc, cpc := udp(t), &cutConn{PacketConn: udp(t)}
	got := make(chan quicResult, 1)
	go func() {
		p, err := ServerQUIC(ctx, spc, ServerConfig{Identity: server, Name: "s",
			Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{Kind: "peer"}, nil }})
		got <- quicResult{p, err}
	}()
	cli, err := ClientQUIC(ctx, cpc, spc.LocalAddr(), ClientConfig{Identity: client, Fingerprint: server.Fingerprint, Node: "c"})
	if err != nil {
		t.Fatal(err)
	}
	srv := <-got
	if srv.err != nil {
		t.Fatal(srv.err)
	}
	t.Cleanup(func() { _ = cli.Close(); _ = srv.p.Close() })

	var most time.Duration
	for end := time.Now().Add(2500 * time.Millisecond); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		most = max(most, cli.Quiet())
	}
	if most > 1500*time.Millisecond {
		t.Fatalf("a live path was quiet for %v", most)
	}

	cpc.cut.Store(true)
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if cli.Quiet() >= 2*time.Second {
			return
		}
	}
	t.Fatalf("a cut path was quiet for only %v", cli.Quiet())
}

// OpenAndWait gives up when its context ends, with the context's cause,
// even while the other side says nothing.
func TestOpenAndWait_ContextCanceled_ReturnsCause(t *testing.T) {
	server, client := newID(t), newID(t)
	srv, cli := quicPair(t, server, ClientConfig{Identity: client, Fingerprint: server.Fingerprint, Node: "c"}, time.Minute)
	if srv.err != nil || cli.err != nil {
		t.Fatalf("server %v, client %v", srv.err, cli.err)
	}
	hold := make(chan struct{})
	t.Cleanup(func() { close(hold) })
	go srv.p.Serve(func(_ *Peer, _ wire.Header, c net.Conn) { <-hold; _ = c.Close() })

	cause := errors.New("gave up")
	ctx, cancel := context.WithCancelCause(context.Background())
	time.AfterFunc(100*time.Millisecond, func() { cancel(cause) })
	start := time.Now()
	_, err := cli.p.OpenAndWait(ctx, wire.Header{Op: wire.OpDial})
	if !errors.Is(err, cause) {
		t.Fatalf("got %v, want %v", err, cause)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("gave up after %v", took)
	}
}
