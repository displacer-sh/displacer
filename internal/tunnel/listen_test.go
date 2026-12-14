package tunnel

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// TestListen_CtxEndsMidHandshake_AbortsAndWaits leaves a connection in
// its handshake when ctx ends. Listen must close it and return only once
// its handshake goroutine is done, not leave it to run until the
// handshake times out.
func TestListen_CtxEndsMidHandshake_AbortsAndWaits(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cfg := ServerConfig{Identity: newID(t), Name: "agent", Token: "tok",
		Authorize: func(wire.Hello, string, bool) (Auth, error) { return Auth{}, nil }}
	done := make(chan error, 1)
	go func() { done <- Listen(ctx, ln, cfg, func(p *Peer) { _ = p.Close() }) }()

	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	time.Sleep(100 * time.Millisecond) // accepted, its handshake waiting for a ClientHello
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Listen = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Listen didn't return")
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := c.Read(make([]byte, 1)); errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("the connection in its handshake is still open after Listen returned")
	}
}
