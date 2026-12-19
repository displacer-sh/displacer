package maplayout

import "testing"

func TestLayout_HubCentre_StarEvenWhenHostsPullHarder(t *testing.T) {
	t.Parallel()
	in := Input{
		Hosts: []Host{{ID: "a", Name: "a", Kind: KindServer, Online: true}, {ID: "b", Name: "b", Kind: KindServer, Online: true},
			{ID: "c", Name: "c", Kind: KindTeam, Online: true}},
		Hub:   &Hub{ID: "hub"},
		Links: []Link{{A: "a", B: "b", Kind: LinkP2P}, {A: "b", B: "c", Kind: LinkDirect}},
	}
	if isStar(in, newAffinity(in)) {
		t.Fatal("hosts pull harder than the hub, yet a star")
	}
	in.Hub.Centre = true
	if !isStar(in, newAffinity(in)) {
		t.Fatal("a hub asked to be the centre, yet no star")
	}
	r := Layout(in, Options{})
	if r.Hub == nil || r.Hub.Centre != (Point{}) || len(r.Problems) > 0 {
		t.Fatalf("hub %+v, problems %v", r.Hub, r.Problems)
	}
}
