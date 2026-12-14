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
// bits over 2^53. Dijkstra ties go to the lower vertex.
//
//   - A route between hosts leaves its tile from the corner nearest (by
//     that cost) to Ports[band], seed "trunk|<band>|<host>", follows the
//     shortest-path tree to it, runs along the band offset to its lane
//     (lane i of n over that band, in Routes' order, gap
//     min(0.035, 0.8·BandWidth/(n-1))), and comes in the same way at
//     the far end. Rest is the same with no offset.
//   - A route within a host runs from any corner of its tile to the
//     nearest corner of the other's, seed "route|<from>-><to>".
type Roads struct {
	Vertices [][2]int       `json:"vertices"`
	Adj      [][]int        `json:"adj"`
	Ports    map[string]int `json:"ports"`
	Noise    float64        `json:"noise"`
}

// addRoads adds each host's gutter network to its HostShape, for
// Options.Roads.
func (s *lay) addRoads(res *Result) {
	for i := range res.Hosts {
		hs := &res.Hosts[i]
		h := s.byID[hs.ID]
		g := s.gutterOf(h)
		rd := &Roads{Adj: g.adj, Ports: map[string]int{}, Noise: 0.6 * s.o.Wiggle}
		for _, v := range g.keys {
			rd.Vertices = append(rd.Vertices, [2]int{v.X, v.Y})
		}
		for j := range res.Bands {
			b := &res.Bands[j]
			if end := slices.Index([]string{b.A, b.B}, h.ID); end >= 0 {
				rd.Ports[b.ID] = s.trunkOf(h, b, end).pv
			}
		}
		hs.Roads = rd
	}
}
