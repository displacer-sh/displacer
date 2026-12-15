package maplayout

import (
	"container/heap"
	"math"
	"slices"
)

// gutters is a territory's road network: the honeycomb of gutters between
// its slots. A vertex is where three slots' gutters meet; an edge runs
// between two neighbouring slots. Every slot, empty or full, is solid, so
// a container arriving in a slot never lands on a road.
type gutters struct {
	keys []vkey
	idx  map[vkey]int
	adj  [][]int
	rim  []bool // within rimBand of the territory's outline
}

// rimBand is how near a territory's outline a vertex is on its rim. A
// road along the rim would lie on the outline, so a gutter there costs
// rimCost more: routes take it only to reach a band's port.
const (
	rimBand = 0.1
	rimCost = 8.0
)

// buildGutters builds a host's gutter network: the vertices at the
// corners of its slots and of the ring beyond them that lie inside its
// territory or on its outline, and the edges joining them.
func buildGutters(h *host) *gutters {
	g := &gutters{idx: map[vkey]int{}}
	inside := func(v vkey) bool { return insideConvex(h.poly, v.point(), 0) || onOutline(h.poly, v.point()) }
	around := spiral(slotCount(h.rings + 1))
	for _, a := range around {
		for c := range 6 {
			if v := corner(h.at.Add(a), c); inside(v) {
				g.idx[v] = 0
			}
		}
	}
	for v := range g.idx {
		g.keys = append(g.keys, v)
	}
	slices.SortFunc(g.keys, func(a, b vkey) int {
		if a.less(b) {
			return -1
		}
		if b.less(a) {
			return 1
		}
		return 0
	})
	g.rim = make([]bool, len(g.keys))
	for i, v := range g.keys {
		g.idx[v] = i
		g.rim[i] = !insideConvex(h.poly, v.point(), rimBand)
	}
	g.adj = make([][]int, len(g.keys))
	for _, a := range around {
		for c := range 6 {
			u, ok1 := g.idx[corner(h.at.Add(a), c)]
			v, ok2 := g.idx[corner(h.at.Add(a), (c+1)%6)]
			if ok1 && ok2 && !slices.Contains(g.adj[u], v) {
				g.adj[u] = append(g.adj[u], v)
				g.adj[v] = append(g.adj[v], u)
			}
		}
	}
	for i := range g.adj {
		slices.Sort(g.adj[i])
	}
	return g
}

func (g *gutters) point(i int) Point { return g.keys[i].point() }

// onOutline is whether p lies on the polygon's outline.
func onOutline(poly []Point, p Point) bool {
	for i := range poly {
		if onSegment(p, poly[i], poly[(i+1)%len(poly)], 1e-6) {
			return true
		}
	}
	return false
}

// portSources are the vertices a band's port at p roots its trunk at: the
// vertex it is on, the two ends of the gutter it lies on, or else the one
// portVertex picks.
func (g *gutters) portSources(p, normal Point, solid, padded [][]Point) []int {
	for v := range g.keys {
		if dist(g.point(v), p) <= 1e-6 {
			return []int{v}
		}
	}
	for u, vs := range g.adj {
		for _, v := range vs {
			if u < v && onSegment(p, g.point(u), g.point(v), 1e-6) {
				return []int{u, v}
			}
		}
	}
	return []int{g.portVertex(p, normal, solid, padded)}
}

// shortest runs Dijkstra from the sources (vertex -> starting cost). An
// edge costs its length, scaled by up to 1+noise by a hash of the seed and
// the edge, so the same seed meanders the same way every time, and by
// 1+crowd for the containers beside it. Ties go to the lower vertex index,
// so the tree is fixed.
func (g *gutters) shortest(src map[int]float64, seed string, noise float64, crowd map[edgeKey]float64) (d []float64, prev []int) {
	n := len(g.keys)
	d, prev = make([]float64, n), make([]int, n)
	for i := range d {
		d[i], prev[i] = math.Inf(1), -1
	}
	pq := &vheap{}
	for _, v := range sortedKeys(src) {
		d[v] = src[v]
		heap.Push(pq, vitem{src[v], v})
	}
	for pq.Len() > 0 {
		it := heap.Pop(pq).(vitem)
		if it.d > d[it.v] {
			continue
		}
		for _, w := range g.adj[it.v] {
			a, b := g.keys[min(it.v, w)], g.keys[max(it.v, w)]
			k := itoa(a.X) + "," + itoa(a.Y) + ":" + itoa(b.X) + "," + itoa(b.Y)
			c := d[it.v] + dist(g.point(it.v), g.point(w))*(1+noise*hash01(seed, k))*(1+crowd[edgeOf(it.v, w)])
			if c < d[w]-1e-12 || (math.Abs(c-d[w]) <= 1e-12 && it.v < prev[w]) {
				d[w], prev[w] = c, it.v
				heap.Push(pq, vitem{c, w})
			}
		}
	}
	return d, prev
}

// walk follows prev from v back to a source.
func walk(prev []int, v int) []int {
	var out []int
	for ; v >= 0; v = prev[v] {
		out = append(out, v)
		if len(out) > len(prev) {
			break
		}
	}
	return out
}

// sortedKeys is m's keys in order, so searches start the same way every
// time.
func sortedKeys(m map[int]float64) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// vitem is a vertex in a shortest-path search, at distance d.
type vitem struct {
	d float64
	v int
}

// vheap is a min-heap of vitems for container/heap. Ties go to the lower
// vertex, so searches are deterministic.
type vheap []vitem

// Len is the heap's size.
func (h vheap) Len() int { return len(h) }

// Less orders by distance, then by vertex.
func (h vheap) Less(i, j int) bool {
	return h[i].d < h[j].d || (h[i].d == h[j].d && h[i].v < h[j].v)
}

// Swap swaps two items.
func (h vheap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

// Push adds a vitem.
func (h *vheap) Push(x any) { *h = append(*h, x.(vitem)) }

// Pop removes and returns the last item.
func (h *vheap) Pop() any {
	old := *h
	it := old[len(old)-1]
	*h = old[:len(old)-1]
	return it
}

// tileCorners maps a slot's gutter vertices (by corner) to vertex indices.
func (g *gutters) tileCorners(a Axial) map[int]int {
	out := map[int]int{}
	for c := range 6 {
		if v, ok := g.idx[corner(a, c)]; ok {
			out[c] = v
		}
	}
	return out
}

// portPad is how far a port's straight run keeps from tiles where it can.
const portPad = 0.08

// portVertex is the vertex a band's port at p joins the gutters by: of
// those whose straight run to p clears every slot (padded, else as drawn),
// the one nearest, counting a run that comes in at a slant from the
// territory's edge (normal points out of it) as longer, so a route enters
// about square to the edge.
func (g *gutters) portVertex(p, normal Point, solid, padded [][]Point) int {
	score := make([]float64, len(g.keys))
	in := normal.Scale(-1).Unit()
	for i := range g.keys {
		r := g.point(i).Sub(p)
		l := r.Len()
		cos := 1.0
		if l > 1e-9 {
			cos = r.Dot(in) / l
		}
		score[i] = l * (1 + 1.5*(1-cos))
	}
	order := make([]int, len(g.keys))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case score[a] < score[b]-1e-12:
			return -1
		case score[b] < score[a]-1e-12:
			return 1
		}
		return a - b
	})
	clear := func(v int, polys [][]Point) bool {
		for _, s := range polys {
			if segmentHits(g.point(v), p, s) {
				return false
			}
		}
		return true
	}
	for _, polys := range [][][]Point{padded, solid} {
		for _, v := range order {
			if clear(v, polys) {
				return v
			}
		}
	}
	// No run is clear (the port sits against a tile): take the one that
	// crosses the least of the tiles.
	best, bv := math.Inf(1), order[0]
	for _, v := range order {
		if c := score[v] + 8*insideRun(p, g.point(v), solid); c < best-1e-12 {
			best, bv = c, v
		}
	}
	return bv
}

// insideRun is about how much of the run from a to b lies inside the polygons.
func insideRun(a, b Point, polys [][]Point) float64 {
	const n = 24
	in := 0
	for i := 1; i < n; i++ {
		p := lerp(a, b, float64(i)/n)
		for _, s := range polys {
			if insideConvex(s, p, 0) {
				in++
				break
			}
		}
	}
	return dist(a, b) * float64(in) / n
}
