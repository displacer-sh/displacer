package controller

import (
	"errors"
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
