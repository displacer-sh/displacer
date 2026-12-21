package node

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// TestRunProxy_HoldInPlace_WaitsForRecentConnections: a move tells the
// proxies to hold before the old copy stops. A connection the proxy let
// through just before, still in its handshake, is finished first, and one
// opened after waits for the release instead of reaching the old copy.
func TestRunProxy_HoldInPlace_WaitsForRecentConnections(t *testing.T) {
	_, eng := newFakeDocker(t)
	dialed := make(chan net.Conn, 4)
	r := New(eng, "laptop", func(context.Context, string, string, string, string, int) (net.Conn, error) {
		a, b := net.Pipe()
		dialed <- b
		return a, nil
	}, Options{ProxyImage: "alpine/socat"})
	spec := wire.ProxySpec{Project: "app", Service: "pg", Ports: []int{5432}, Target: "devbox"}
	if err := r.RunProxy(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	px := r.proxies["app/pg"]
	connect := func() net.Conn {
		c, err := net.Dial("tcp", px.listeners[0].Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_, _ = fmt.Fprintf(c, "%s%s 10.0.0.9\n", sourceTag, px.secret)
		return c
	}

	early := connect()
	up := <-dialed
	held := make(chan error, 1)
	start := time.Now()
	go func() {
		spec.Hold = true
		held <- r.RunProxy(t.Context(), spec)
	}()
	select {
	case <-held:
		t.Fatal("holding returned while a connection let through just before was still open")
	case <-time.After(100 * time.Millisecond):
	}
	_ = early.Close()
	_ = up.Close()
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Errorf("holding took %v, want it to end when the connection closed", d)
	}

	_ = connect()
	select {
	case <-dialed:
		t.Fatal("a connection opened while held reached the old copy")
	case <-time.After(100 * time.Millisecond):
	}
	spec.Hold = false
	if err := r.RunProxy(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	select {
	case <-dialed:
	case <-time.After(time.Second):
		t.Fatal("release didn't let the held connection through")
	}
}
