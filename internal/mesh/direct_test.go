package mesh

import (
	"net"
	"testing"
)

// deadAddr is a loopback address nothing listens at.
func deadAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := ln.Addr().String()
	_ = ln.Close()
	return a
}

// An agent whose saved address is stale is reached through the hub. Once
// the link learns where it listens now, it goes direct, says which
// address it dialed, and the streams keep working.
func TestConnectDirect_StaleAddrThenNewOne_GoesDirectFromRelayed(t *testing.T) {
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hubAddr := hub.listen(t, ctx)
	agent := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer agent.Close()
	live := agent.listen(t, ctx)
	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()
	for _, n := range []testNode{agent, laptop} {
		if _, err := n.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"}); err != nil {
			t.Fatalf("%s join hub: %v", n.Name(), err)
		}
		waitPath(t, n, "hub", PathDirect)
	}

	stale := deadAddr(t)
	spec := LinkSpec{Name: "a", Kind: KindAgent, Fingerprint: agent.id.Fingerprint, Token: "atoken",
		Addrs: []string{stale}, Relays: []string{"hub"}, Dial: true}
	laptop.AddLink(spec)
	roundTrip(t, ctx, laptop, "a")
	for _, l := range laptop.Links() {
		if l.Name == "a" && (l.Path == PathDirect || l.Dialed != "") {
			t.Fatalf("link went direct with only a stale address: %+v", l)
		}
	}

	spec.Addrs = []string{stale, live}
	laptop.AddLink(spec)
	waitPath(t, laptop, "a", PathDirect)
	roundTrip(t, ctx, laptop, "a")
	for _, l := range laptop.Links() {
		if l.Name == "a" && l.Dialed != live {
			t.Errorf("Dialed = %q, want %q", l.Dialed, live)
		}
	}
}
