package mesh

import (
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// cutConn is a datagram connection that silently drops every packet both
// ways once cut, like a hole-punched path that died.
type cutConn struct {
	net.PacketConn
	cut *atomic.Bool
}

func (c cutConn) WriteTo(b []byte, a net.Addr) (int, error) {
	if c.cut.Load() {
		return len(b), nil
	}
	return c.PacketConn.WriteTo(b, a)
}

func (c cutConn) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		n, a, err := c.PacketConn.ReadFrom(b)
		if err != nil || !c.cut.Load() {
			return n, a, err
		}
	}
}

// SetReadBuffer and SetWriteBuffer are no-ops, as on icePacketConn, so
// quic-go doesn't warn.
func (cutConn) SetReadBuffer(int) error  { return nil }
func (cutConn) SetWriteBuffer(int) error { return nil }

// sessions is how many sessions n's link to peer has.
func sessions(n testNode, peer string) int {
	for _, l := range n.Links() {
		if l.Name == peer {
			return l.Sessions
		}
	}
	return 0
}

// A hole-punched link keeps its relayed session as a standby. When the
// punched path goes silent, a dial waiting on it moves to the relay within
// about quietAfter, and the link then runs relayed.
func TestMesh_PunchedPathCut_NewStreamsTakeStandbyRelay(t *testing.T) {
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hubAddr := hub.listen(t, ctx)
	agent := newTestNode(t, ctx, "b", RoleAgent, "btoken")
	defer agent.Close()
	var cut atomic.Bool
	laptop := newTestNodeWith(t, ctx, "laptop", RoleLaptop, "", func(c *Config) {
		c.punched = func(pc net.PacketConn) net.PacketConn { return cutConn{pc, &cut} }
		c.LegacyP2P = true
	})
	defer laptop.Close()
	for _, n := range []testNode{agent, laptop} {
		if _, err := n.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"}); err != nil {
			t.Fatalf("%s join hub: %v", n.Name(), err)
		}
	}
	laptop.AddLink(LinkSpec{Name: "b", Kind: KindAgent, Fingerprint: agent.id.Fingerprint, Token: "btoken",
		Relays: []string{"hub"}, Dial: true})
	waitPath(t, laptop, "b", PathP2P)

	// Past a drain check, the idle relayed session is still there.
	time.Sleep(drainCheck + time.Second)
	if got := sessions(laptop, "b"); got != 2 {
		t.Fatalf("a punched link kept %d sessions, want the punched one and a relayed standby", got)
	}
	roundTrip(t, ctx, laptop, "b")

	// A dial that starts on the dead path is retried on the relay once the
	// path goes quiet, well before QUIC's 5 s idle timeout closes it.
	cut.Store(true)
	start := time.Now()
	c, err := laptop.Dial(ctx, "b", "", "p", "svc", 80)
	if err != nil {
		t.Fatalf("dial after the cut: %v", err)
	}
	_ = c.Close()
	took := time.Since(start)
	t.Logf("a dial started at the cut got through after %v", took)
	if took > 4*time.Second {
		t.Errorf("a dial started at the cut took %v, want about %v", took, quietAfter)
	}
	waitPath(t, laptop, "b", PathRelay)
	roundTrip(t, ctx, laptop, "b")
	roundTrip(t, ctx, agent, "laptop")
}
