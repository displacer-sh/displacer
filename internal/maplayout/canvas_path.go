package maplayout

import (
	"container/heap"
	"math"
	"slices"
)

// What a band pays for ground near other bands: running within one cell
// of another band (so bands spread rather than run in parallel), and
// running on another band's gutter edge, to cross it (see canvasRoute).
const (
	nearBand   = 0.35
	shareEdge  = 3.0
	nearHubCut = 1.2 // within this of the hub's centre, legs may share
)

// canvasRoute is a run on the canvas: Dijkstra from the sources (vertex
// -> starting cost) to the cheapest target. An edge costs its length,
// scaled by up to 1+noise by an FNV hash of the seed and the edge (so a
// band meanders its own way among equal paths, the same way every time),
// plus nearBand for each end within a cell of another band. Strict, it
// never runs on another band's gutter edge; crossOnly, it may, at
// shareEdge, but never on two in a row (on a honeycomb two runs cross
// only by sharing one edge, so that allows crossings and nothing more);
// share, it may run on them at shareEdge an edge. Near the
// hub legs may always share, at shareEdge (past six legs they must).
// Entries and targets are only ever ends. Ties go to the lower vertex
// index. It returns the vertices, source first, or nil.
func (s *lay) canvasRoute(c *canvas, src, dst map[int]float64, seed string, mode int) []int {
	n := len(c.keys)
	// state 2v: at v; 2v+1: at v, having come by another band's edge
	d, prev := make([]float64, 2*n), make([]int, 2*n)
	for i := range d {
		d[i], prev[i] = math.Inf(1), -1
	}
	pq := &vheap{}
	for _, v := range sortedKeys(src) {
		d[2*v] = src[v]
		heap.Push(pq, vitem{src[v], 2 * v})
	}
	noise := 0.5 * s.o.Wiggle
	for pq.Len() > 0 {
		it := heap.Pop(pq).(vitem)
		if it.d > d[it.v] {
			continue
		}
		v, onShared := it.v/2, it.v%2 == 1
		if _, ok := dst[v]; ok {
			continue // a target is an end: nothing runs on through it
		}
		for _, w := range c.adj[v] {
			_, isDst := dst[w]
			if !c.free[w] && !isDst || !s.edgeClear(c, v, w) {
				continue
			}
			e := [2]int{min(v, w), max(v, w)}
			a, b := c.keys[e[0]], c.keys[e[1]]
			k := itoa(a.X) + "," + itoa(a.Y) + ":" + itoa(b.X) + "," + itoa(b.Y)
			cost := dist(c.point(v), c.point(w)) * (1 + noise*hash01(seed, k))
			next := 2 * w
			if _, ok := c.usedE[e]; ok {
				hub := c.nearHub(v, s) && c.nearHub(w, s)
				if !hub && (mode == strict || mode == crossOnly && onShared) {
					continue
				}
				cost += shareEdge
				if !hub {
					next++
				}
			}
			if c.near[w] > 0 {
				cost += nearBand
			}
			if cd := d[it.v] + cost; cd < d[next]-1e-12 || (math.Abs(cd-d[next]) <= 1e-12 && it.v < prev[next]) {
				d[next], prev[next] = cd, it.v
				heap.Push(pq, vitem{cd, next})
			}
		}
	}
	best, bv := math.Inf(1), -1
	for _, v := range sortedKeys(dst) {
		for _, st := range []int{2 * v, 2*v + 1} {
			if t := d[st] + dst[v]; t < best-1e-12 {
				best, bv = t, st
			}
		}
	}
	if bv < 0 {
		return nil
	}
	var vs []int
	for st := bv; st >= 0; st = prev[st] {
		vs = append(vs, st/2)
		if len(vs) > 2*n {
			break
		}
	}
	slices.Reverse(vs)
	return vs
}

// The ways canvasRoute may treat other bands' gutters.
const (
	strict    = iota // never run on them
	crossOnly        // cross them: one edge at a time
	share            // share them, at a price, when nothing else will do
)

// run is canvasRoute crossing (a crossing costs shareEdge: a band goes
// round when that is shorter), else sharing: a band runs along another's
// gutters only when there is no other way.
func (s *lay) run(c *canvas, src, dst map[int]float64, seed string) []int {
	for _, m := range []int{crossOnly, share} {
		if vs := s.canvasRoute(c, src, dst, seed, m); vs != nil {
			return vs
		}
	}
	return nil
}

// nearHub reports whether vertex v is close enough to the hub that legs
// may share it.
func (c *canvas) nearHub(v int, s *lay) bool {
	return s.hubPoly != nil && dist(c.point(v), s.hubC) < nearHubCut
}

// take marks a band's run as held, and the ground within a cell of it
// (two gutter steps) as near a band.
func (c *canvas) take(vs []int, band string) {
	near := map[int]bool{}
	for i, v := range vs {
		c.usedV[v] = band
		if i > 0 {
			c.usedE[[2]int{min(vs[i-1], v), max(vs[i-1], v)}] = band
		}
		near[v] = true
		for _, w := range c.adj[v] {
			near[w] = true
			for _, x := range c.adj[w] {
				near[x] = true
			}
		}
	}
	for v := range near {
		c.near[v]++
	}
}

// portEnds are h's ports not yet taken, as Dijkstra ends: each costs a
// little more the further its crossing sits from its edge's middle, so a
// lone band leaves near the middle of the edge that faces its way.
func (s *lay) portEnds(c *canvas, h *host) (map[int]float64, map[int]canvasPort) {
	ps := s.portsOf(c, h)
	ends := map[int]float64{}
	for v, p := range ps {
		if _, run := c.usedV[v]; c.ports[v] || c.ports[p.in] || run {
			delete(ps, v)
			continue
		}
		ends[v] = 0.15 * dist(p.at, edgeMid(h, p.edge))
	}
	return ends, ps
}

// edgeMid is the middle of h's edge k.
func edgeMid(h *host, k int) Point { return lerp(h.poly[k], h.poly[(k+1)%6], 0.5) }

// portOf is a band end's Port from its canvas port.
func portOf(h *host, p canvasPort) Port {
	return Port{Host: h.ID, Edge: p.edge, At: p.at, Normal: edgeNormal(p.edge)}
}
