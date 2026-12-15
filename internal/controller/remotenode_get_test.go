package controller

import (
	"context"
	"errors"
	"net"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
)

// TestRemoteNode_NoSession_KeepsWhy has no session to the agent. The
// error is ErrNotConnected and still says why there is none.
func TestRemoteNode_NoSession_KeepsWhy(t *testing.T) {
	why := errors.New("its certificate changed")
	r := NewRemoteNode("devbox", func(string) (*tunnel.Peer, error) { return nil, why })
	_, err := r.get()
	if !errors.Is(err, ErrNotConnected) || !errors.Is(err, why) {
		t.Fatalf("get = %v, want ErrNotConnected and why", err)
	}
}

// TestRemoteNodeDial_WithDial_UsesItOverTheSession gives a RemoteNode its
// own dial. Dial hands it the node's session and the service, and returns
// what it returns.
func TestRemoteNodeDial_WithDial_UsesItOverTheSession(t *testing.T) {
	sess := &tunnel.Peer{Name: "devbox"}
	want := errors.New("dialed")
	var got []any
	r := NewRemoteNode("devbox", func(string) (*tunnel.Peer, error) { return sess, nil }).WithDial(
		func(_ context.Context, p *tunnel.Peer, project, service string, port int) (net.Conn, error) {
			got = []any{p, project, service, port}
			return nil, want
		})
	if _, err := r.Dial(t.Context(), "proj", "web", 8080); !errors.Is(err, want) {
		t.Fatalf("Dial = %v, want the dial's error", err)
	}
	if len(got) != 4 || got[0] != sess || got[1] != "proj" || got[2] != "web" || got[3] != 8080 {
		t.Fatalf("dial got %v", got)
	}
}
