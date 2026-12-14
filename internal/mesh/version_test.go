package mesh

import (
	"errors"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

func TestUpgrade_PeerWithoutP2PQUIC_RefusedBeforeOffering(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := newTestNode(t, ctx, "a", RoleAgent, "tok")
	defer n.Close()
	v := wire.This()
	v.Build = "0.0.9"
	v.Features = slices.DeleteFunc(slices.Clone(v.Features), func(f string) bool { return f == wire.FeatP2PQUIC })
	// The peer has no session: refusing must come before anything is sent.
	err := n.upgrade(ctx, LinkSpec{Name: "b"}, &tunnel.Peer{Name: "b", Version: v})
	var fe *wire.FeatureError
	if !errors.As(err, &fe) || fe.Node != "b" || fe.Feature != wire.FeatP2PQUIC {
		t.Errorf("err = %v, want a refusal naming b and p2pQUIC", err)
	}
}
