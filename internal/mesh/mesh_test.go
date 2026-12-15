package mesh

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// echo is a runtime handler whose every service echoes.
func echo(_ *tunnel.Peer, h wire.Header, c net.Conn) {
	defer func() { _ = c.Close() }()
	if h.Op != wire.OpDial {
		tunnel.Reply(c, nil, nil)
		return
	}
	tunnel.Reply(c, nil, nil)
	_, _ = io.Copy(c, c)
}

// testNode is a mesh node with its identity, for tests.
type testNode struct {
	*Mesh
	id *tunnel.Identity
}

// newTestNode starts a node whose services echo. A hub keeps pins in a
// temporary file.
func newTestNode(t *testing.T, ctx context.Context, name string, role Role, token string) testNode {
	t.Helper()
	return newTestNodeWith(t, ctx, name, role, token, nil)
}

// newTestNodeWith is newTestNode with set, if any, changing its Config.
func newTestNodeWith(t *testing.T, ctx context.Context, name string, role Role, token string, set func(*Config)) testNode {
	t.Helper()
	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Name: name, Identity: id, Role: role, Token: token, Loopback: true,
		Log: slog.New(slog.DiscardHandler)}
	if role != RoleHub {
		cfg.Handler = echo
	}
	if role == RoleHub {
		cfg.Pins = NewFilePins(filepath.Join(t.TempDir(), "pins.json"))
	}
	if set != nil {
		set(&cfg)
	}
	return testNode{Mesh: New(ctx, cfg), id: id}
}

// listen accepts sessions for n on a loopback port until ctx ends, and
// returns the port's address. The test waits for the listener to stop.
func (n testNode) listen(t *testing.T, ctx context.Context) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = n.Listen(ctx, ln)
	}()
	t.Cleanup(func() { <-done })
	return ln.Addr().String()
}

// roundTrip echoes a line through a service on node to, from node from.
func roundTrip(t *testing.T, ctx context.Context, from testNode, to string) {
	t.Helper()
	roundTripAs(t, ctx, from, to, "")
}

// roundTripAs is roundTrip for owner's project: between agents, the owner
// must have introduced them.
func roundTripAs(t *testing.T, ctx context.Context, from testNode, to, owner string) {
	t.Helper()
	c, err := from.Dial(ctx, to, owner, "p", "svc", 80)
	if err != nil {
		t.Fatalf("%s dial %s: %v", from.Name(), to, err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write([]byte("ping\n")); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil || line != "ping\n" {
		t.Fatalf("%s -> %s: got %q, %v", from.Name(), to, line, err)
	}
}

// waitPath waits for n's link to peer to reach the path want.
func waitPath(t *testing.T, n testNode, peer string, want Path) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		for _, l := range n.Links() {
			if l.Name == peer && l.Path == want {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s: link to %s never reached %s: %+v", n.Name(), peer, want, n.Links())
}

// A hub, a laptop, an agent that listens (a) and an egress-only agent (b)
// all connect. The laptop reaches a directly, and b through the hub and
// then hole-punched, and agents reach laptop services over the same link.
// Once introduced, a sorts first, so it opens the link to b. With b not
// listening, a goes through the laptop as a relay and then punches through.
// Every kind of link keeps the other node's version.
func TestMesh_HubLaptopTwoAgents_AllPairsConnectAndUpgrade(t *testing.T) {
	ctx := t.Context()

	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hubAddr := hub.listen(t, ctx)

	listener := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer listener.Close()
	aAddr := listener.listen(t, ctx)

	natted := newTestNode(t, ctx, "b", RoleAgent, "btoken")
	defer natted.Close()

	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()

	for _, n := range []testNode{natted, laptop} {
		h, err := n.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"})
		if err != nil {
			t.Fatalf("%s join hub: %v", n.Name(), err)
		}
		if h.Name != "hub" || h.Fingerprint != hub.id.Fingerprint {
			t.Fatalf("join returned %+v", h)
		}
		waitPath(t, n, "hub", PathDirect)
	}

	laptop.AddLink(LinkSpec{Name: "a", Kind: KindAgent, Fingerprint: listener.id.Fingerprint, Token: "atoken",
		Addrs: []string{aAddr}, Relays: []string{"hub"}, Dial: true})
	laptop.AddLink(LinkSpec{Name: "b", Kind: KindAgent, Fingerprint: natted.id.Fingerprint, Token: "btoken",
		Relays: []string{"hub"}, Dial: true})

	roundTrip(t, ctx, laptop, "a")
	roundTrip(t, ctx, laptop, "b")
	waitPath(t, laptop, "a", PathDirect)
	waitPath(t, laptop, "b", PathP2P)
	roundTrip(t, ctx, laptop, "b")
	roundTrip(t, ctx, natted, "laptop")

	introduce := func(to, about testNode, addrs []string, initiator bool) {
		err := laptop.Introduce(ctx, to.Name(), wire.Intro{Name: about.Name(), Fingerprint: about.id.Fingerprint,
			Addrs: addrs, Initiator: initiator, Relays: []string{"laptop"}})
		if err != nil {
			t.Fatalf("introduce %s to %s: %v", about.Name(), to.Name(), err)
		}
	}
	introduce(listener, natted, nil, true)
	introduce(natted, listener, []string{aAddr}, false)
	owner := tunnel.OwnerID(laptop.id.Fingerprint)
	roundTripAs(t, ctx, listener, "b", owner)
	roundTripAs(t, ctx, natted, "a", owner)
	waitPath(t, listener, "b", PathP2P)
	roundTripAs(t, ctx, listener, "b", owner)

	for _, n := range []testNode{laptop, listener, natted, hub} {
		for _, l := range n.Links() {
			if !l.Seen || l.Version.Proto != wire.Proto || !l.Version.Has(wire.FeatStats) {
				t.Errorf("%s's link to %s (%s) kept version %+v", n.Name(), l.Name, l.Path, l.Version)
			}
		}
	}
}

// An agent refuses a wrong token from a node it wasn't introduced to. An
// introduced peer may dial services but not call the runtime's RPCs.
func TestMesh_Authorize_RejectsUnknownAndRunsOnlyDialForPeers(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer agent.Close()
	addr := agent.listen(t, ctx)
	other := newTestNode(t, ctx, "x", RoleAgent, "xtoken")
	defer other.Close()

	tests := []struct {
		name, token string
		wantErr     bool
	}{
		{"wrong token, not introduced", "nope", true},
		{"right token", "atoken", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: other.id,
				Fingerprint: agent.id.Fingerprint, Token: tt.token, Node: "probe"})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if p != nil {
				_ = p.Close()
			}
		})
	}

	laptopID, _ := tunnel.LoadOrCreateIdentity(t.TempDir())
	ctl, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: laptopID,
		Fingerprint: agent.id.Fingerprint, Token: "atoken", Node: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ctl.Close() }()
	if err := ctl.Call(ctx, wire.MIntroduce, wire.Intro{Name: "x", Fingerprint: other.id.Fingerprint}, nil); err != nil {
		t.Fatal(err)
	}
	other.AddLink(LinkSpec{Name: "a", Kind: KindPeer, Fingerprint: agent.id.Fingerprint, Addrs: []string{addr}, Dial: true})
	roundTripAs(t, ctx, other, "a", tunnel.OwnerID(laptopID.Fingerprint))
	p, err := other.Peer("a")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Call(ctx, wire.MStatus, wire.Ref{Project: "p"}, nil); err == nil {
		t.Fatal("a peer ran an RPC")
	}
}

// Two laptops that give the same name, one after the other, are two
// owners: a controller's owner comes from its certificate. The agent's
// handler answers whose project a stream is for.
func TestMesh_Authorize_ControllersAreOwnersByCertificate(t *testing.T) {
	ctx := t.Context()
	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	whose := func(p *tunnel.Peer, h wire.Header, c net.Conn) {
		defer func() { _ = c.Close() }()
		tunnel.Reply(c, p.Auth.Owner+"|"+h.Owner, nil)
	}
	agent := testNode{Mesh: New(ctx, Config{Name: "a", Identity: id, Role: RoleAgent, Token: "atoken",
		Loopback: true, Handler: whose, Log: slog.New(slog.DiscardHandler)}), id: id}
	defer agent.Close()
	addr := agent.listen(t, ctx)

	seen := map[string]bool{}
	for range 2 {
		lid, err := tunnel.LoadOrCreateIdentity(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		p, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: lid,
			Fingerprint: id.Fingerprint, Token: "atoken", Node: "laptop"})
		if err != nil {
			t.Fatal(err)
		}
		var got string
		if err := p.Call(ctx, wire.MStatus, wire.Ref{Project: "demo"}, &got); err != nil {
			t.Fatal(err)
		}
		_ = p.Close()
		waitGone(t, agent, "laptop")
		if want := tunnel.OwnerID(lid.Fingerprint) + "|"; got != want {
			t.Fatalf("owner = %q, want %q", got, want)
		}
		seen[got] = true
	}
	if len(seen) != 2 {
		t.Fatalf("two laptops got one owner: %v", seen)
	}
}
