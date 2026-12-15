package maplayout

import (
	"math"
	"slices"
)

// canvas is the open ground's road network: the same honeycomb of gutters
// the routes inside a territory run on, carried on across the whole map.
// Bands, relayed legs and move trails run along its edges only, so every
// run lies along one of the lattice's three edge directions and every turn
// is one of its corners. A vertex is free when it keeps BandClear from
// every territory and label and keeps off the hub; the six vertices round
// the hub are its entries, usable only as a leg's end.
type canvas struct {
	keys  []vkey
	idx   map[vkey]int
	adj   [][]int
	free  []bool
	entry []int // the hub's entries, by corner (0 at the right, clockwise)
	isEnt map[int]int
	// used marks the edges and vertices bands have taken, by band: later
	// bands keep off them (see canvasRoute).
	usedE map[[2]int]string
	usedV map[int]string
	near  map[int]int  // how many bands run within a cell of a vertex
	ports map[int]bool // vertices taken as some band's port
}

// newCanvas builds the network over the map's extent and a margin, and
// marks which vertices and edges a band may use.
func (s *lay) newCanvas() *canvas {
	lo, hi := Point{-1, -1}, Point{1, 1}
	for _, h := range s.hosts {
		for _, p := range append(slices.Clone(h.poly), h.label...) {
			lo = Point{math.Min(lo[0], p[0]), math.Min(lo[1], p[1])}
			hi = Point{math.Max(hi[0], p[0]), math.Max(hi[1], p[1])}
		}
	}
	lo, hi = lo.Sub(Point{3, 3}), hi.Add(Point{3, 3})
	c := &canvas{idx: map[vkey]int{}, isEnt: map[int]int{}, usedE: map[[2]int]string{}, usedV: map[int]string{}, near: map[int]int{}, ports: map[int]bool{}}
	var slots []Axial
	q0, q1 := int(math.Floor(lo[0]/cos30))-1, int(math.Ceil(hi[0]/cos30))+1
	for q := q0; q <= q1; q++ {
		r0, r1 := int(math.Floor(lo[1]-float64(q)/2))-1, int(math.Ceil(hi[1]-float64(q)/2))+1
		for r := r0; r <= r1; r++ {
			slots = append(slots, Axial{q, r})
		}
	}
	for _, a := range slots {
		for k := range 6 {
			c.idx[corner(a, k)] = 0
		}
	}
	for v := range c.idx {
		c.keys = append(c.keys, v)
	}
	slices.SortFunc(c.keys, func(a, b vkey) int {
		if a.less(b) {
			return -1
		}
		if b.less(a) {
			return 1
		}
		return 0
	})
	for i, v := range c.keys {
		c.idx[v] = i
	}
	c.adj = make([][]int, len(c.keys))
	for _, a := range slots {
		for k := range 6 {
			u, v := c.idx[corner(a, k)], c.idx[corner(a, (k+1)%6)]
			if !slices.Contains(c.adj[u], v) {
				c.adj[u] = append(c.adj[u], v)
				c.adj[v] = append(c.adj[v], u)
			}
		}
	}
	for i := range c.adj {
		slices.Sort(c.adj[i])
	}
	c.free = make([]bool, len(c.keys))
	for i := range c.keys {
		c.free[i] = s.groundClear(c.point(i))
	}
	if s.hubPoly != nil {
		for k := range 6 {
			v := c.idx[corner(s.hubAt, k)]
			c.entry = append(c.entry, v)
			c.isEnt[v] = k
			c.free[v] = false
		}
	}
	return c
}

func (c *canvas) point(i int) Point { return c.keys[i].point() }

// vertexAt is the gutter vertex at p, if p is one.
func (c *canvas) vertexAt(p Point) (int, bool) {
	k := vkey{int(math.Round(p[0] * 6 / math.Sqrt(3))), int(math.Round(p[1] * 2))}
	v, ok := c.idx[k]
	if !ok || dist(c.point(v), p) > 1e-3 {
		return 0, false
	}
	return v, true
}

// groundClear reports whether p keeps BandClear from every territory and
// label, and off the hub.
func (s *lay) groundClear(p Point) bool {
	cl := s.o.BandClear
	for _, h := range s.hosts {
		if insideConvex(hexPoly(h.centre, h.rad+cl/cos30), p, 0) || insideConvex(grow(h.label, 0.1), p, 0) {
			return false
		}
	}
	return s.hubPoly == nil || !insideConvex(silhouette(s.hubC, s.o.HubRadius+cl/cos30, s.o.HubLift), p, 0)
}

// edgeClear reports whether the edge u-v may be run on: it keeps clear of
// every territory and label, and of the hub unless it is an entry's spoke.
func (s *lay) edgeClear(c *canvas, u, v int) bool {
	a, b := c.point(u), c.point(v)
	cl := s.o.BandClear * 0.9
	for _, h := range s.hosts {
		if segmentHits(a, b, hexPoly(h.centre, h.rad+cl/cos30)) || segmentHits(a, b, grow(h.label, 0.08)) {
			return false
		}
	}
	_, eu := c.isEnt[u]
	_, ev := c.isEnt[v]
	if eu && ev {
		return false
	}
	return eu || ev || s.hubPoly == nil || !segmentHits(a, b, silhouette(s.hubC, s.o.HubRadius+cl/cos30, s.o.HubLift))
}

// grow is an axis-aligned box (as rectPoly makes it) grown by d all round.
func grow(box []Point, d float64) []Point {
	return rectPoly(box[0][0]-d, box[0][1]-d, box[2][0]+d, box[2][1]+d)
}

// canvasPort is where a band can leave a territory: a gutter edge from a
// vertex inside the territory (in) out to a free vertex (out), crossing
// the territory's edge (not its label edge) at at.
type canvasPort struct {
	in, out int
	edge    int
	at      Point
}

// portsOf lists h's possible ports, by out vertex: where a gutter crosses
// one of its edges clear of the corners; failing any (a small empty host,
// whose spokes all leave through its corners), where one leaves by a
// corner.
func (s *lay) portsOf(c *canvas, h *host) map[int]canvasPort {
	if out := s.edgePorts(c, h); len(out) > 0 {
		return out
	}
	if out := s.rimPorts(c, h); len(out) > 0 {
		return out
	}
	return s.cornerPorts(c, h)
}

// rimPorts are h's ports where its outline runs along its outer gutters
// (a territory drawn tight round its slots): a gutter from a vertex on
// the outline straight out to a free vertex, the outline's port at that
// vertex. The label edge and its corners aside.
func (s *lay) rimPorts(c *canvas, h *host) map[int]canvasPort {
	out := map[int]canvasPort{}
	for v := range c.keys {
		if !c.free[v] {
			continue
		}
		for _, u := range c.adj[v] {
			at := c.point(u)
			if !onOutline(h.poly, at) {
				continue
			}
			dir := c.point(v).Sub(at).Unit()
			best, bk := math.Inf(-1), -1
			for k := range 6 {
				if k == labelEdge || !onSegment(at, h.poly[k], h.poly[(k+1)%6], 1e-6) {
					continue
				}
				if f := edgeNormal(k).Dot(dir); f > best {
					best, bk = f, k
				}
			}
			if bk < 0 || best <= 0 || onSegment(at, h.poly[labelEdge], h.poly[(labelEdge+1)%6], 1e-6) {
				continue
			}
			out[v] = canvasPort{in: u, out: v, edge: bk, at: at}
		}
	}
	return out
}

// cornerPorts are the gutters from inside h out to a free vertex through
// one of its corners, the corners of its label edge aside.
func (s *lay) cornerPorts(c *canvas, h *host) map[int]canvasPort {
	out := map[int]canvasPort{}
	for v := range c.keys {
		if !c.free[v] {
			continue
		}
		for _, u := range c.adj[v] {
			if !insideConvex(h.poly, c.point(u), 0.1) {
				continue
			}
			for k, p := range h.poly {
				if k == labelEdge || k == (labelEdge+1)%6 || !onSegment(p, c.point(u), c.point(v), 1e-6) {
					continue
				}
				out[v] = canvasPort{in: u, out: v, edge: k, at: p}
			}
		}
	}
	return out
}

// edgePorts are h's ports through its edges, clear of their corners.
func (s *lay) edgePorts(c *canvas, h *host) map[int]canvasPort {
	out := map[int]canvasPort{}
	for v := range c.keys {
		if !c.free[v] {
			continue
		}
		for _, u := range c.adj[v] {
			if !insideConvex(h.poly, c.point(u), 0.1) {
				continue
			}
			for k := range 6 {
				a, b := h.poly[k], h.poly[(k+1)%6]
				if k == labelEdge || !segmentsCross(c.point(u), c.point(v), a, b) {
					continue
				}
				at := crossPoint(c.point(u), c.point(v), a, b)
				if t := at.Sub(a).Dot(b.Sub(a)) / b.Sub(a).Dot(b.Sub(a)); t > 0.08 && t < 0.92 {
					out[v] = canvasPort{in: u, out: v, edge: k, at: at}
				}
			}
		}
	}
	return out
}

// crossPoint is where lines ab and cd meet.
func crossPoint(a, b, c, d Point) Point {
	r, q := b.Sub(a), d.Sub(c)
	t := (c.Sub(a)[0]*q[1] - c.Sub(a)[1]*q[0]) / (r[0]*q[1] - r[1]*q[0])
	return a.Add(r.Scale(t))
}
