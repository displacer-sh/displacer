package tunnel

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/quic-go/quic-go"

	"displacer.sh/displacer/internal/wire"
)

func udp(t *testing.T) net.PacketConn {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	return pc
}

type quicResult struct {
	p   *Peer
	err error
}

// quicPair runs ServerQUIC on one socket and ClientQUIC from another.
// The server gives up after wait.
func quicPair(t *testing.T, server *Identity, cc ClientConfig, wait time.Duration) (srv, cli quicResult) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	t.Cleanup(cancel)
	spc, cpc := udp(t), udp(t)
	got := make(chan quicResult, 1)
	go func() {
		p, err := ServerQUIC(ctx, spc, ServerConfig{Identity: server, Name: "s",
			Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{Kind: "peer"}, nil }})
		got <- quicResult{p, err}
	}()
	p, err := ClientQUIC(context.Background(), cpc, spc.LocalAddr(), cc)
	cli = quicResult{p, err}
	srv = <-got
	t.Cleanup(func() {
		for _, r := range []quicResult{srv, cli} {
			if r.p != nil {
				_ = r.p.Close()
			}
		}
	})
	return srv, cli
}

func TestQUIC_Handshake_StreamsAndHalfClose(t *testing.T) {
	server, client := newID(t), newID(t)
	srv, cli := quicPair(t, server, ClientConfig{Identity: client, Fingerprint: server.Fingerprint, Node: "c"}, time.Minute)
	if srv.err != nil || cli.err != nil {
		t.Fatalf("server %v, client %v", srv.err, cli.err)
	}
	if srv.p.Name != "c" || srv.p.Fingerprint != client.Fingerprint || cli.p.Name != "s" {
		t.Fatalf("names %q/%q, fingerprint %q", srv.p.Name, cli.p.Name, srv.p.Fingerprint)
	}
	// The server echoes each stream until the client's end, then closes.
	go srv.p.Serve(func(_ *Peer, _ wire.Header, c net.Conn) {
		_, _ = io.Copy(c, c)
		_ = c.Close()
	})
	for i := range 3 {
		c, err := cli.p.Open(wire.Header{Op: "echo"})
		if err != nil {
			t.Fatal(err)
		}
		msg := strings.Repeat("x", 1<<20+i)
		go func() { _, _ = io.WriteString(c, msg); closeWrite(c) }()
		b, err := io.ReadAll(c)
		if err != nil || string(b) != msg {
			t.Fatalf("stream %d: %d bytes back, err %v", i, len(b), err)
		}
		_ = c.Close()
	}
}

func TestQUIC_WrongFingerprint_Refused(t *testing.T) {
	server, client := newID(t), newID(t)
	_, cli := quicPair(t, server, ClientConfig{Identity: client, Fingerprint: newID(t).Fingerprint, Node: "c"}, time.Second)
	if cli.err == nil {
		t.Fatal("a server with another certificate was accepted")
	}
}

func TestQUIC_OtherALPN_SaysRebuild(t *testing.T) {
	server, client := newID(t), newID(t)
	spc := udp(t)
	go func() {
		p, err := ServerQUIC(context.Background(), spc, ServerConfig{Identity: server, Name: "s",
			Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{}, nil }})
		if err == nil {
			_ = p.Close()
		}
	}()
	tr := &quic.Transport{Conn: udp(t)}
	defer func() { _ = tr.Close() }()
	tc := &tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{client.Cert}, NextProtos: []string{"displacer-p2p/0"}} //nolint:gosec // a test client
	_, err := tr.Dial(context.Background(), spc.LocalAddr(), tc, quicConfig(0, false))
	if err == nil || !strings.Contains(quicErr(err).Error(), "rebuild and redeploy") {
		t.Fatalf("err = %v", err)
	}
}
