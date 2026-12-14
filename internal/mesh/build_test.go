package mesh

import (
	"errors"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

// An older node offers WebRTC with the "ice" RPC; a newer one says to
// rebuild, and the link stays as it is.
func TestMesh_OlderBuildsOffer_SaysRebuild(t *testing.T) {
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	hubAddr := hub.listen(t, ctx)
	agent := newTestNode(t, ctx, "b", RoleAgent, "btoken")
	defer agent.Close()
	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()
	for _, n := range []testNode{agent, laptop} {
		if _, err := n.JoinHub(ctx, HubSpec{Addr: hubAddr, Token: "hubtoken"}); err != nil {
			t.Fatal(err)
		}
	}
	laptop.AddLink(LinkSpec{Name: "b", Kind: KindAgent, Fingerprint: agent.id.Fingerprint, Token: "btoken",
		Relays: []string{"hub"}, Dial: true})
	roundTrip(t, ctx, laptop, "b")
	p, err := laptop.Session(ctx, "b")
	if err != nil {
		t.Fatal(err)
	}
	err = p.Call(ctx, wire.MICE, map[string]string{"sdp": "v=0"}, nil)
	if err == nil || !strings.Contains(err.Error(), "rebuild and redeploy laptop") {
		t.Fatalf("err = %v", err)
	}
	roundTrip(t, ctx, laptop, "b")
}

func TestOlderBuild_PeerErrors_SayRebuildOnlyForUnknownMethod(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err     string
		rebuild bool
	}{
		{`unknown method "p2p"`, true},
		{"peers may not rpc here", true},
		{"ice: connection failed", false},
	}
	for _, tt := range tests {
		got := olderBuild("devbox", errors.New(tt.err)).Error()
		if strings.Contains(got, "rebuild and redeploy it") != tt.rebuild || !strings.Contains(got, tt.err) {
			t.Errorf("olderBuild(%q) = %q", tt.err, got)
		}
	}
}
