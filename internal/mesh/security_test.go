package mesh

import (
	"context"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// controller connects to an agent with its token, as a laptop does.
func controller(t *testing.T, ctx context.Context, agent testNode, addr, name string) (*tunnel.Peer, *tunnel.Identity) {
	t.Helper()
	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: agent.id.Fingerprint, Token: "atoken", Node: name})
	if err != nil {
		t.Fatalf("controller %s: %v", name, err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p, id
}

// waitGone waits until n has no session to peer.
func waitGone(t *testing.T, n testNode, peer string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := n.Peer(peer); err != nil {
			return
		}
	}
	t.Fatalf("%s still has a session to %s", n.Name(), peer)
}

// A token holder must not take over the name of a node the agent already
// knows by another certificate: an introduced peer, the hub, or another
// laptop that is connected. It would be handed their streams. Once a
// laptop's daemon is gone, it may come back with a new identity.
func TestMesh_Authorize_NameHeldByAnotherCertificate_Refused(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer agent.Close()
	addr := agent.listen(t, ctx)
	peerID, _ := tunnel.LoadOrCreateIdentity(t.TempDir())

	alice, _ := controller(t, ctx, agent, addr, "alice")
	if err := alice.Call(ctx, wire.MIntroduce, wire.Intro{Name: "pg", Fingerprint: peerID.Fingerprint}, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pg", "alice"} {
		id, _ := tunnel.LoadOrCreateIdentity(t.TempDir())
		p, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: agent.id.Fingerprint, Token: "atoken", Node: name})
		if err == nil {
			_ = p.Close()
			t.Errorf("a second certificate took the name %q", name)
		}
	}

	_ = alice.Close()
	waitGone(t, agent, "alice")
	controller(t, ctx, agent, addr, "alice")
}

// A peer agent dials only the projects of owners who introduced it: one
// that is compromised, or run by someone else, can't reach every owner's
// services on the agent by naming them.
func TestMesh_PeerDial_OnlyForOwnersWhoIntroducedIt(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer agent.Close()
	addr := agent.listen(t, ctx)
	pg := newTestNode(t, ctx, "pg", RoleAgent, "pgtoken")
	defer pg.Close()

	alice, aliceID := controller(t, ctx, agent, addr, "alice")
	_, bobID := controller(t, ctx, agent, addr, "bob")
	if err := alice.Call(ctx, wire.MIntroduce, wire.Intro{Name: "pg", Fingerprint: pg.id.Fingerprint}, nil); err != nil {
		t.Fatal(err)
	}
	pg.AddLink(LinkSpec{Name: "a", Kind: KindPeer, Fingerprint: agent.id.Fingerprint, Addrs: []string{addr}, Dial: true})
	roundTripAs(t, ctx, pg, "a", tunnel.OwnerID(aliceID.Fingerprint))

	for _, owner := range []string{tunnel.OwnerID(bobID.Fingerprint), ""} {
		c, err := pg.Dial(ctx, "a", owner, "p", "svc", 80)
		if err == nil {
			_ = c.Close()
			t.Errorf("pg dialed owner %q's project, which it wasn't introduced for", owner)
		}
	}
}

// One owner can't point a peer another owner introduced at another
// certificate; both may introduce the same one.
func TestMesh_Introduce_AnotherOwnersPeer_NotRepointed(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer agent.Close()
	addr := agent.listen(t, ctx)
	real, _ := tunnel.LoadOrCreateIdentity(t.TempDir())
	fake, _ := tunnel.LoadOrCreateIdentity(t.TempDir())

	alice, _ := controller(t, ctx, agent, addr, "alice")
	bob, _ := controller(t, ctx, agent, addr, "bob")
	if err := alice.Call(ctx, wire.MIntroduce, wire.Intro{Name: "pg", Fingerprint: real.Fingerprint}, nil); err != nil {
		t.Fatal(err)
	}
	if err := bob.Call(ctx, wire.MIntroduce, wire.Intro{Name: "pg", Fingerprint: fake.Fingerprint}, nil); err == nil {
		t.Error("bob re-pointed alice's peer")
	}
	if spec, _ := agent.Spec("pg"); spec.Fingerprint != real.Fingerprint {
		t.Errorf("pg is pinned to %s, want alice's", spec.Fingerprint)
	}
	if err := bob.Call(ctx, wire.MIntroduce, wire.Intro{Name: "pg", Fingerprint: real.Fingerprint}, nil); err != nil {
		t.Errorf("bob couldn't introduce the same peer: %v", err)
	}
	if err := bob.Call(ctx, wire.MIntroduce, wire.Intro{Name: "alice", Fingerprint: fake.Fingerprint}, nil); err == nil {
		t.Error("bob introduced a peer under a connected laptop's name")
	}
}

// A hub relays and does STUN; it has no business making a member gather
// ICE candidates (which reveal LAN addresses) and send STUN checks
// wherever the offer says.
func TestMesh_HubOffer_Refused(t *testing.T) {
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hubAddr := hub.listen(t, ctx)
	agent := newTestNode(t, ctx, "b", RoleAgent, "btoken")
	defer agent.Close()
	if _, err := agent.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"}); err != nil {
		t.Fatal(err)
	}
	waitPath(t, agent, "hub", PathDirect)
	var err error
	// The hub may still hold the session the join's first-use check opened.
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var p *tunnel.Peer
		if p, err = hub.Session(ctx, "b"); err != nil {
			t.Fatal(err)
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = p.Call(cctx, wire.MP2P, wire.P2PParams{Ufrag: "u", Pwd: "p", Candidates: []string{"x"}}, nil)
		cancel()
		if err == nil || err.Error() != "EOF" {
			break
		}
	}
	if err == nil || !strings.Contains(err.Error(), "may not") {
		t.Errorf("a hub's offer was taken up: %v", err)
	}
}
