package tunnel

import (
	"context"
	"net"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// TestPipe_OneSideGoneOtherIdle_Returns closes one side of a Pipe while
// the other stays open and silent. net.Pipe can't half-close, so the
// EOF can't be passed on: Pipe must close both and return instead of
// waiting for the idle side.
func TestPipe_OneSideGoneOtherIdle_Returns(t *testing.T) {
	a, aPeer := net.Pipe()
	b, bPeer := net.Pipe()
	defer func() { _ = bPeer.Close() }()
	done := make(chan struct{})
	go func() { Pipe(a, b); close(done) }()
	_ = aPeer.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Pipe still waiting for the idle side")
	}
}

// TestServe_SessionEnds_WaitsForHandlers ends a session while a stream's
// handler still runs. Serve must not return before the handler does, so
// whoever waits for Serve also waits for what its handlers start.
func TestServe_SessionEnds_WaitsForHandlers(t *testing.T) {
	server := newID(t)
	got := make(chan *Peer, 1)
	addr := listenVersioned(t, server, nil, got)
	cp, err := DialTCP(context.Background(), addr, ClientConfig{Identity: newID(t), Fingerprint: server.Fingerprint,
		Token: "tok", Node: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cp.Close() }()
	sp := <-got

	entered, release := make(chan struct{}), make(chan struct{})
	served := make(chan struct{})
	go func() {
		sp.Serve(func(_ *Peer, _ wire.Header, c net.Conn) {
			close(entered)
			<-release
			_ = c.Close()
		})
		close(served)
	}()
	if _, err := cp.Open(wire.Header{Op: "x"}); err != nil {
		t.Fatal(err)
	}
	<-entered
	_ = sp.Close()
	select {
	case <-served:
		t.Fatal("Serve returned while a handler still ran")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	select {
	case <-served:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve didn't return after its handler did")
	}
}
