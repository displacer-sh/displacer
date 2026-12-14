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
}

// buildGutters builds a host's gutter network: the vertices at the
// corners of its slots and of the ring beyond them that lie inside its
// territory, and the edges joining them.
func buildGutters(h *host) *gutters {
	g := &gutters{idx: map[vkey]int{}}
	inside := func(v vkey) bool { return insideConvex(h.poly, v.point(), 0.1) }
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
	for i, v := range g.keys {
		g.idx[v] = i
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

// shortest runs Dijkstra from the sources (vertex -> starting cost). An
// edge costs its length, scaled by up to 1+noise by a hash of the seed and
// the edge: the same seed meanders the same way every time. Ties go to
// the lower vertex index, so the tree is fixed.
func (g *gutters) shortest(src map[int]float64, seed string, noise float64) (d []float64, prev []int) {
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
			c := d[it.v] + dist(g.point(it.v), g.point(w))*(1+noise*hash01(seed, k))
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

// portVertex is the vertex nearest p whose straight run to p clears every
// slot of the host.
func (g *gutters) portVertex(p Point, solid [][]Point) int {
	order := make([]int, len(g.keys))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		da, db := dist(g.point(a), p), dist(g.point(b), p)
		switch {
		case da < db-1e-12:
			return -1
		case db < da-1e-12:
			return 1
		}
		return a - b
	})
	for _, v := range order {
		ok := true
		for _, s := range solid {
			if segmentHits(g.point(v), p, s) {
				ok = false
				break
			}
		}
		if ok {
			return v
		}
	}
	return order[0]
}
