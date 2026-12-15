package maplayout

import (
	"slices"
	"testing"
)

func TestLayout_Scenarios_NoOverlaps(t *testing.T) {
	o := DefaultOptions()
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			hub := hubOf(r, o)
			for i, a := range r.Hosts {
				if r.Hub != nil && convexGap(a.Polygon, hub) < o.HubGap-1e-3 {
					t.Errorf("%s is closer than HubGap to the hub", a.ID)
				}
				for _, b := range r.Hosts[i+1:] {
					if g := convexGap(a.Polygon, b.Polygon); g < o.HostGap-1e-3 {
						t.Errorf("%s and %s: gap %.3f", a.ID, b.ID, g)
					}
					if convexGap(labelPoly(a), b.Polygon) < 0 || convexGap(labelPoly(b), a.Polygon) < 0 ||
						convexGap(labelPoly(a), labelPoly(b)) < 0 {
						t.Errorf("%s and %s: a label overlaps", a.ID, b.ID)
					}
				}
				var tiles [][]Point
				for _, s := range a.Slots {
					sil := silhouette(s.Centre, o.TileRadius, o.TileLift)
					for _, p := range sil {
						if !insideConvex(a.Polygon, p, 0.05) {
							t.Fatalf("%s slot %d pokes out of its territory", a.ID, s.Index)
						}
					}
					for _, other := range tiles {
						if convexGap(sil, other) < 0 {
							t.Fatalf("%s slot %d overlaps another", a.ID, s.Index)
						}
					}
					tiles = append(tiles, sil)
				}
			}
		})
	}
}

func TestLayout_Scenarios_BandsLandOnPorts(t *testing.T) {
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			hs := hostByID(r)
			entries := map[Point]int{}
			for _, b := range r.Bands {
				if b.Path[0] != b.Ports[0].At || b.Path[len(b.Path)-1] != b.Ports[1].At {
					t.Errorf("%s: path does not start and end at its ports", b.ID)
				}
				for i, p := range b.Ports {
					h := hs[[]string{b.A, b.B}[i]]
					e := p.Edge
					if e == h.LabelEdge {
						t.Errorf("%s: port on %s's label edge", b.ID, h.ID)
					}
					if !onSegment(p.At, h.Polygon[e], h.Polygon[(e+1)%6], 1e-3) {
						t.Errorf("%s: port not on %s's edge %d", b.ID, h.ID, e)
					}
				}
				if b.ViaHub != (r.Hub != nil && slices.Contains(b.Path, r.Hub.Centre)) {
					t.Errorf("%s: via hub %v but path through the hub's centre %v", b.ID, b.ViaHub, !b.ViaHub)
				}
			}
			if r.Hub != nil {
				m := (len(r.Hub.Entries) + 5) / 6
				for _, e := range r.Hub.Entries {
					if entries[e.At]++; entries[e.At] > m {
						t.Errorf("%d legs share hub entry %v", entries[e.At], e.At)
					}
				}
			}
		})
	}
}

func TestLayout_Scenarios_BandsClearOfTerritoriesAndHub(t *testing.T) {
	o := DefaultOptions()
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			hub := hubOf(r, o)
			for _, b := range r.Bands {
				for _, p := range samples(b.Path, 0.02) {
					for _, h := range r.Hosts {
						if insideConvex(h.Polygon, p, 1e-3) || insideConvex(labelPoly(h), p, 1e-3) {
							t.Fatalf("%s enters %s (or its label) at %v", b.ID, h.ID, p)
						}
					}
					if r.Hub != nil && !b.ViaHub && insideConvex(hub, p, 1e-3) {
						t.Fatalf("%s is not relayed but crosses the hub", b.ID)
					}
				}
			}
			if len(r.Problems) > 0 {
				t.Errorf("problems: %v", r.Problems)
			}
		})
	}
}

func TestLayout_Scenarios_RoutesLandAndClear(t *testing.T) {
	o := DefaultOptions()
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			cs, hs := containerByID(r), hostByID(r)
			bands := map[string]Band{}
			for _, b := range r.Bands {
				bands[b.ID] = b
			}
			hub := hubOf(r, o)
			for _, rt := range r.Routes {
				if rt.Unrouted {
					continue
				}
				a, b := cs[rt.From], cs[rt.To]
				// a route meets a lower wall at the base, an upper one at the top face
				onTile := func(p, c Point) bool {
					return onBoundary(p, hexPoly(c, o.TileRadius), 1e-3) ||
						onBoundary(p, hexPoly(c.Add(Point{0, -o.TileLift}), o.TileRadius), 1e-3)
				}
				if !onTile(rt.Path[0], a.Centre) || !onTile(rt.Path[len(rt.Path)-1], b.Centre) {
					t.Errorf("%s: does not start and end on its tiles", rt.ID)
				}
				for _, p := range samples(rt.Path, 0.01) {
					for _, c := range r.Containers {
						if c.ID != a.ID && c.ID != b.ID && insideConvex(silhouette(c.Centre, o.TileRadius, o.TileLift), p, 1e-3) {
							t.Fatalf("%s crosses tile %s at %v", rt.ID, c.ID, p)
						}
					}
					for _, h := range r.Hosts {
						if h.ID != a.Host && h.ID != b.Host && insideConvex(h.Polygon, p, 1e-3) {
							t.Fatalf("%s crosses host %s", rt.ID, h.ID)
						}
					}
					if r.Hub != nil && (rt.Band == "" || !bands[rt.Band].ViaHub) && insideConvex(hub, p, 1e-3) {
						t.Fatalf("%s crosses the hub", rt.ID)
					}
				}
				if a.Host == b.Host {
					for _, p := range rt.Path {
						if !insideConvex(hs[a.Host].Polygon, p, 0) {
							t.Errorf("local route %s leaves its territory", rt.ID)
						}
					}
					continue
				}
				bd := bands[rt.Band]
				for _, port := range bd.Ports {
					found := false
					for _, p := range rt.Path {
						if dist(p, port.At) <= abs(rt.Offset)+1e-3 {
							found = true
						}
					}
					if !found {
						t.Errorf("%s does not pass %s's port on %s", rt.ID, bd.ID, port.Host)
					}
				}
			}
		})
	}
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func TestLayout_RelayedBesideDirect_Dropped(t *testing.T) {
	tests := []struct {
		name    string
		links   []Link
		kind    LinkKind
		dropped []string
	}{
		{"relayed and direct", []Link{{A: "nas", B: "mac", Kind: LinkRelayed}, {A: "mac", B: "nas", Kind: LinkDirect}}, LinkDirect, []string{"mac|nas"}},
		{"relayed and p2p", []Link{{A: "mac", B: "nas", Kind: LinkP2P}, {A: "mac", B: "nas", Kind: LinkRelayed}}, LinkP2P, []string{"mac|nas"}},
		{"relayed alone", []Link{{A: "mac", B: "nas", Kind: LinkRelayed}}, LinkRelayed, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Layout(Input{Hosts: []Host{hMac, hNas}, Hub: &Hub{ID: "hub"}, Links: tt.links}, Options{})
			if len(r.Bands) != 1 || r.Bands[0].Kind != tt.kind {
				t.Fatalf("bands %+v, want one %s", r.Bands, tt.kind)
			}
			if !slices.Equal(r.Dropped, tt.dropped) {
				t.Errorf("dropped %v, want %v", r.Dropped, tt.dropped)
			}
		})
	}
}

func TestLayout_RelayedLegs_OwnHubEntries(t *testing.T) {
	in := scenarioFleet(14, 30)
	for i := range in.Links {
		in.Links[i].Kind = LinkRelayed
	}
	r := Layout(in, Options{})
	faces := map[int]int{}
	for _, e := range r.Hub.Entries {
		faces[e.Corner]++
	}
	for f, n := range faces {
		if n > (len(r.Hub.Entries)+5)/6 {
			t.Errorf("corner %d holds %d entries", f, n)
		}
	}
	for i, a := range r.Bands {
		for _, b := range r.Bands[i+1:] {
			if n := crossings(a.Path, b.Path); n > 0 && a.ViaHub && b.ViaHub && sharesHost(a, b) {
				t.Logf("%s and %s cross %d times", a.ID, b.ID, n)
			}
		}
	}
}

func sharesHost(a, b Band) bool { return a.A == b.A || a.A == b.B || a.B == b.A || a.B == b.B }
