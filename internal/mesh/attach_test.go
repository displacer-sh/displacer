package mesh

import (
	"context"
	"errors"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
)

// dialAgent opens a session from n to a new agent, as maintain would
// before attaching it.
func dialAgent(t *testing.T, n testNode) *tunnel.Peer {
	t.Helper()
	agent := newTestNode(t, t.Context(), "a", RoleAgent, "atoken")
	t.Cleanup(agent.Close)
	addr := agent.listen(t, t.Context())
	p, err := tunnel.DialTCP(t.Context(), addr, tunnel.ClientConfig{Identity: n.id,
		Fingerprint: agent.id.Fingerprint, Token: "atoken", Node: n.Name()})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestAdopt_LinkRemovedDuringHandshake_SessionRefused removes a link
// while its maintain is in a handshake. The session that handshake
// brings back must be closed, not make the link again.
func TestAdopt_LinkRemovedDuringHandshake_SessionRefused(t *testing.T) {
	n := newTestNode(t, t.Context(), "laptop", RoleLaptop, "")
	defer n.Close()
	p := dialAgent(t, n)
	link, stop := context.WithCancel(t.Context())
	stop() // RemoveLink ran while the handshake did
	err := n.adopt(link, p, LinkSpec{Name: "a", Kind: KindAgent}, PathDirect, "", nil)
	if !errors.Is(err, errClosed) {
		t.Fatalf("adopt = %v, want errClosed", err)
	}
	if _, ok := n.Spec("a"); ok {
		t.Fatal("the removed link came back")
	}
	select {
	case <-p.Done():
	default:
		t.Fatal("the refused session is still open")
	}
}

// TestGoTracked_AfterClose_RunsNothing starts work on a closed mesh. It
// must not run: Close has already waited, and an Add after that Wait
// races it.
func TestGoTracked_AfterClose_RunsNothing(t *testing.T) {
	n := newTestNode(t, t.Context(), "laptop", RoleLaptop, "")
	p := dialAgent(t, n)
	n.Close()
	if n.goTracked(func() { t.Error("ran after Close") }) {
		t.Fatal("goTracked ran after Close")
	}
	if n.attach(n.ctx, p, PathDirect, "", nil) {
		t.Fatal("attach took a session after Close")
	}
}
