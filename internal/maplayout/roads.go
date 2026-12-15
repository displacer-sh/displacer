package maplayout

import "slices"

// Roads is one host's gutter network: everything a client needs to lay
// a route itself after a container moves, exactly as Layout would.
//
// Vertex i is the gutter vertex (X, Y) = Vertices[i], at
// (X·√3/6, Y/2) in units; Adj[i] lists its neighbours. A slot at axial
// (q, r) has corner c at (3q+DX[c], q+2r+DY[c]) with DX = 2,1,-1,-2,-1,1
// and DY = 0,1,1,0,-1,-1; its tile corner c is at the slot's centre plus
// TileRadius at 60c degrees.
//
// An edge u-v (u the lower key, X then Y) costs its length times
// 1 + Noise·h, h being FNV-1a 64 of seed, 0, "uX,uY:vX,vY", 0, top 53
// bits over 2^53, times 1 + the sum of Crowd[w] over each container whose
// slot has the edge as its wall w (corners w and w+1). Dijkstra ties go to
// the lower vertex.
//
// A route meets a tile at a door: of its lower corners 0 to 3 on the
// network, the nearest by that cost (ties to the lower corner), then of
// the lower walls (0 to 2) at that corner the one whose gutter middle
// (halfway between its corners' vertices) is nearer the road's next point
// (ties to the lower wall). The route runs from the middle of that wall of
// the tile, TileRadius·√3/2 out at 30+60w degrees, to the gutter middle
// and on along the road. A tile with no lower corner on the network is
// left from its nearest corner, as before: tile corner, then vertex.
//
//   - A route between hosts leaves its tile by its door toward
//     Ports[band] (where the tree ends, the road's next point is the
//     band's end at that host), seed "trunk|<band>|<host>", follows the
//     shortest-path tree to it, runs along the band offset to its lane
//     (lane i of n over that band, in Routes' order, gap
//     min(0.035, 0.8·BandWidth/(n-1))), and comes in the same way at
//     the far end. Rest is the same with no offset.
//   - A route within a host runs from the lower corners of its tile (all
//     its corners if none is on the network), seed "route|<from>-><to>",
//     to the other's door (where the tree ends, the next point is the
//     first tile's centre), and leaves its own tile by the lower wall at
//     its starting corner whose gutter middle is nearer the road's second
//     vertex, or the far gutter middle if there is none.
type Roads struct {
	Vertices [][2]int         `json:"vertices"`
	Adj      [][]int          `json:"adj"`
	Ports    map[string][]int `json:"ports"`
	Noise    float64          `json:"noise"`
	Crowd    [6]float64       `json:"crowd"`
	Rim      []int            `json:"rim"`
	RimCost  float64          `json:"rimCost"`
}

// addRoads adds each host's gutter network to its HostShape, for
// Options.Roads.
func (s *lay) addRoads(res *Result) {
	for i := range res.Hosts {
		hs := &res.Hosts[i]
		h := s.byID[hs.ID]
		g := s.gutterOf(h)
		rd := &Roads{Adj: g.adj, Ports: map[string][]int{}, Noise: 0.6 * s.o.Wiggle, Crowd: crowdOf(s.o), RimCost: rimCost}
		for _, v := range g.keys {
			rd.Vertices = append(rd.Vertices, [2]int{v.X, v.Y})
			if g.rim[g.idx[v]] {
				rd.Rim = append(rd.Rim, g.idx[v])
			}
		}
		for j := range res.Bands {
			b := &res.Bands[j]
			if end := slices.Index([]string{b.A, b.B}, h.ID); end >= 0 {
				rd.Ports[b.ID] = s.trunkOf(h, b, end).src
			}
		}
		hs.Roads = rd
	}
}
