package maplayout

import "testing"

// relinkInput is the displacer project's own map: one container on this
// Mac, an idle server, and a hub on no host of the map, the server reached
// over kind.
func relinkInput(kind LinkKind) Input {
	return Input{
		Hosts: []Host{{ID: "mac", Name: "This Mac", Kind: KindThisMac, Online: true},
			{ID: "do", Name: "do", Kind: KindServer, Online: true}},
		Hub:        &Hub{ID: "hub"},
		Containers: []Container{{ID: "docs", Host: "mac", Worktree: "main", Service: "docs"}},
		Links:      []Link{{A: "mac", B: "do", Kind: kind}},
	}
}

// gapOf is how far apart a and b stand, edge to edge.
func gapOf(r Result, a, b string) float64 {
	h := hostByID(r)
	return dist(h[a].Centre, h[b].Centre) - h[a].Radius - h[b].Radius
}

func TestLayout_RelayTurnsP2P_ServerComesBackBeside(t *testing.T) {
	fresh := Layout(relinkInput(LinkP2P), Options{})
	want := gapOf(fresh, "mac", "do")

	relayed := Layout(relinkInput(LinkRelayed), Options{})
	in := relinkInput(LinkP2P)
	in.Previous = &relayed.Placement
	after := Layout(in, Options{})

	if got := gapOf(after, "mac", "do"); got > want+1e-6 {
		t.Errorf("once p2p, do stands %.2f from this Mac; laid out fresh it stands %.2f (relayed it stood %.2f)",
			got, want, gapOf(relayed, "mac", "do"))
	}
}
