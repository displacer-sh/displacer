package mesh

import (
	"bufio"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"displacer.sh/displacer/internal/pathsock"
	"displacer.sh/displacer/internal/tunnel"
)

// cutNet is the host's network with a switch that silently drops every
// datagram both ways, like a direct path that died.
type cutNet struct {
	pathsock.System
	cut *atomic.Bool
}

func (n cutNet) ListenUDP(network string, laddr netip.AddrPort) (pathsock.PacketConn, error) {
	pc, err := n.System.ListenUDP(network, laddr)
	if err != nil {
		return nil, err
	}
	return cutPC{pc, n.cut}, nil
}

type cutPC struct {
	pathsock.PacketConn
	cut *atomic.Bool
}

func (c cutPC) WriteToUDPAddrPort(b []byte, a netip.AddrPort) (int, error) {
	if c.cut.Load() {
		return len(b), nil
	}
	return c.PacketConn.WriteToUDPAddrPort(b, a)
}

func (c cutPC) ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error) {
	for {
		n, a, err := c.PacketConn.ReadFromUDPAddrPort(b)
		if err != nil || !c.cut.Load() {
			return n, a, err
		}
	}
}

// echoLine writes a line on c and reads it back.
func echoLine(t *testing.T, c net.Conn, r *bufio.Reader, line string) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte(line)); err != nil {
		t.Fatalf("write %q: %v", line, err)
	}
	got, err := r.ReadString('\n')
	if err != nil || got != line {
		t.Fatalf("echo: got %q, %v, want %q", got, err, line)
	}
}

// A link between two nodes with the path layer starts relayed and moves to
// a direct path. When the direct path dies it moves back to the relay, and
// when the path comes back it moves to it again. One stream opened at the
// start carries bytes the whole way through.
func TestMesh_LinkQUIC_DirectPathCutAndBack_StreamSurvives(t *testing.T) {
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hubAddr := hub.listen(t, ctx)
	var cut atomic.Bool
	cutUDP := func(c *Config) { c.pathNet = cutNet{cut: &cut} }
	agent := newTestNodeWith(t, ctx, "b", RoleAgent, "btoken", cutUDP)
	defer agent.Close()
	laptop := newTestNodeWith(t, ctx, "laptop", RoleLaptop, "", cutUDP)
	defer laptop.Close()
	for _, n := range []testNode{agent, laptop} {
		if _, err := n.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"}); err != nil {
			t.Fatalf("%s join hub: %v", n.Name(), err)
		}
	}
	laptop.AddLink(LinkSpec{Name: "b", Kind: KindAgent, Fingerprint: agent.id.Fingerprint, Token: "btoken",
		Relays: []string{"hub"}, Dial: true})
	waitPath(t, laptop, "b", PathP2P)

	c, err := laptop.Dial(ctx, "b", "", "p", "svc", 80)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	echoLine(t, c, r, "direct\n")

	cut.Store(true)
	start := time.Now()
	waitPath(t, laptop, "b", PathRelay)
	t.Logf("moved to the relay %v after the cut", time.Since(start))
	echoLine(t, c, r, "relayed\n")
	roundTrip(t, ctx, laptop, "b")

	cut.Store(false)
	waitPath(t, laptop, "b", PathP2P)
	echoLine(t, c, r, "direct again\n")
	for _, l := range laptop.Links() {
		if l.Name == "b" && l.Remote == "" {
			t.Errorf("a direct link should say where it reached the node: %+v", l)
		}
	}
}

// When the other end of a link over the path layer goes away, the link
// says it is down within seconds rather than after QUIC's idle timeout.
func TestMesh_LinkQUIC_PeerGone_LinkDownSoon(t *testing.T) {
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hubAddr := hub.listen(t, ctx)
	agent := newTestNode(t, ctx, "b", RoleAgent, "btoken")
	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()
	for _, n := range []testNode{agent, laptop} {
		if _, err := n.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"}); err != nil {
			t.Fatalf("%s join hub: %v", n.Name(), err)
		}
	}
	laptop.AddLink(LinkSpec{Name: "b", Kind: KindAgent, Fingerprint: agent.id.Fingerprint, Token: "btoken",
		Relays: []string{"hub"}, Dial: true})
	waitPath(t, laptop, "b", PathP2P)

	agent.Close()
	start := time.Now()
	for time.Since(start) < pathIdle {
		up := false
		for _, l := range laptop.Links() {
			up = up || l.Name == "b" && l.Connected
		}
		if !up {
			t.Logf("link down %v after the other end went away", time.Since(start))
			if took := time.Since(start); took > 3*pathDead {
				t.Fatalf("link went down after %v, want within about %v", took, 2*pathDead)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("link still up %v after the other end went away", pathIdle)
}

// A link over the path layer closes once it has no path left, whether or
// not its control stream is still there: a node that goes away can end the
// stream first, with nothing after it getting through.
func TestMesh_LinkQUIC_NoPathNoControlStream_LinkDownSoon(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "b", RoleAgent, "btoken")
	defer agent.Close()
	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()

	// QUIC between them over the path layer, relayed by a pipe. The test
	// never opens the control stream.
	near, far := net.Pipe()
	ends := make([]*pathsock.Conn, 2)
	for i, c := range []net.Conn{near, far} {
		ps, err := pathsock.New(ctx, pathsock.Config{Loopback: true, Log: slog.New(slog.DiscardHandler)})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = ps.Close() }()
		ps.SetRelay(c)
		ends[i] = ps
	}
	served := make(chan error, 1)
	go func() {
		sc := agent.serverConfig()
		sc.QUICIdle = pathIdle
		_, err := tunnel.ServerQUIC(ctx, ends[1], sc)
		served <- err
	}()
	spec := LinkSpec{Name: "b", Kind: KindAgent, Fingerprint: agent.id.Fingerprint, Token: "btoken"}
	cc := laptop.clientConfig(spec)
	cc.QUICIdle = pathIdle
	p, err := tunnel.ClientQUIC(ctx, ends[0], pathsock.PeerAddr, cc)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	pl := newPathLink(randomID(), "b", "hub", true)
	pl.ps = ends[0]
	if !laptop.attachWith(ctx, p, PathP2P, "hub", pl, nil) {
		t.Fatal("the session wasn't attached")
	}

	_ = ends[1].Close() // the other end goes away, and the relay with it
	start := time.Now()
	select {
	case <-p.Done():
		t.Logf("link closed %v after the other end went away", time.Since(start))
	case <-time.After(3 * pathDead):
		t.Fatalf("link still up %v after its last path ended", time.Since(start))
	}
}
