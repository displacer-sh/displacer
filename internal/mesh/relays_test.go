package mesh

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
)

// A hub counts the streams it relays and lists the nodes connected to it,
// and a ServeMesh RPC reaches the mesh that answers it.
func TestMesh_HubRelays_CountedAndListed(t *testing.T) {
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hub.cfg.RPCs = map[string]RPC{"status": {From: []string{KindMember},
		ServeMesh: func(_ context.Context, m *Mesh, _ *tunnel.Peer, _ json.RawMessage) (any, error) {
			return len(m.ConnectedNodes()), nil
		}}}
	hubAddr := hub.listen(t, ctx)

	b := newTestNode(t, ctx, "b", RoleAgent, "btoken")
	defer b.Close()
	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()
	for _, n := range []testNode{b, laptop} {
		if _, err := n.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"}); err != nil {
			t.Fatal(err)
		}
		waitPath(t, n, "hub", PathDirect)
	}
	laptop.AddLink(LinkSpec{Name: "b", Kind: KindAgent, Fingerprint: b.id.Fingerprint, Token: "btoken",
		Relays: []string{"hub"}, Dial: true})
	roundTrip(t, ctx, laptop, "b")

	var r RelayInfo
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if rs := hub.Relays(); len(rs) > 0 {
			r = rs[0]
			if r.BytesOut > 0 && r.BytesIn > 0 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if r.From != "laptop" || r.To != "b" || r.BytesOut == 0 || r.BytesIn == 0 || r.Since.IsZero() {
		t.Fatalf("hub relays %+v; want laptop -> b with bytes both ways", hub.Relays())
	}

	nodes := hub.ConnectedNodes()
	if len(nodes) != 2 || nodes[0].Name != "b" || nodes[1].Name != "laptop" {
		t.Fatalf("connected %+v", nodes)
	}
	for _, n := range nodes {
		if n.Kind != KindMember || n.Path != PathDirect || n.Since.IsZero() || n.Fingerprint == "" {
			t.Errorf("connected node %+v", n)
		}
	}

	p, err := laptop.Session(ctx, "hub")
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := p.Call(ctx, "status", struct{}{}, &count); err != nil || count != 2 {
		t.Fatalf("status = %d, %v; want 2", count, err)
	}
}
