package maplayout

import "testing"

// pairWithHub is the smallest world with a hub: this Mac with services
// on it, one empty server linked to it, and the hub, on that server or
// on nothing the project uses.
func pairWithHub(services int, kind LinkKind, on string) Input {
	cs := []Container{c("web", "main", "mac"), c("api", "main", "mac")}
	return keepRoutes(Input{
		Hosts: []Host{hMac, hEdge}, Hub: &Hub{ID: "hub", On: on},
		Containers: cs[:services],
		Links:      []Link{{A: "mac", B: "edge", Kind: kind, LatencyMS: 30}},
		Routes:     []Route{r("web.main", "api.main")},
	})
}

func pathLen(ps []Point) float64 {
	s := 0.0
	for i := 0; i+1 < len(ps); i++ {
		s += dist(ps[i], ps[i+1])
	}
	return s
}

// Two linked hosts and a hub stand close: the hub does not take the
// ground between them, and their band crosses only the gap between
// them. The bound is three HostGaps: the gap itself is between one and
// two (the lattice's steps), and a band runs stepped along the gutters
// and leaves the Mac clear of its label edge.
func TestLayout_TwoHostsAndHub_BandShort(t *testing.T) {
	tests := []struct {
		name     string
		services int
		kind     LinkKind
		on       string
	}{
		{"p2p, hub on nothing used, one service", 1, LinkP2P, ""},
		{"p2p, hub on nothing used, two services", 2, LinkP2P, ""},
		{"direct, hub on nothing used", 2, LinkDirect, ""},
		{"p2p, hub on the server", 2, LinkP2P, "edge"},
		{"direct, hub on the server", 1, LinkDirect, "edge"},
	}
	o := DefaultOptions()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Layout(pairWithHub(tt.services, tt.kind, tt.on), Options{})
			if len(r.Problems) > 0 {
				t.Fatalf("problems: %v", r.Problems)
			}
			if len(r.Bands) != 1 {
				t.Fatalf("bands %+v, want one", r.Bands)
			}
			if n := pathLen(r.Bands[0].Path); n > 3*o.HostGap {
				t.Errorf("band is %.2f long, want at most %.2f: path %v", n, 3*o.HostGap, r.Bands[0].Path)
			}
			hs := hostByID(r)
			if g := convexGap(hs["mac"].Polygon, hs["edge"].Polygon); g > 2*o.HostGap {
				t.Errorf("hosts stand %.2f apart, want at most %.2f", g, 2*o.HostGap)
			}
		})
	}
}
