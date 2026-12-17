package maplayout

import "math"

// A band is found on the canvas's gutters, which keep it off what it must
// go round, and then pulled straight: a gutter run zigzags at every
// vertex, so the band keeps only the turns it needs. From each point it
// runs straight to the furthest point of its run it can reach in a line
// that keeps clear of every territory and label (and of the hub, but for
// a leg's last stretch into its centre) and crosses no more of the bands
// already laid than the run it replaces.

// straighten pulls run straight. run starts on from's outline (its port)
// and ends on to's, or at the hub's centre for a leg (to nil); laid are
// the bands already laid.
func (s *lay) straighten(run []Point, from, to *host, laid [][]Point) []Point {
	if len(run) < 3 {
		return run
	}
	last := len(run) - 1
	out := []Point{run[0]}
	for i := 0; i < last; {
		j := last
		for ; j > i+1; j-- {
			if s.lineClear(run[i], run[j], i == 0, j == last, from, to) &&
				crossLaid([]Point{run[i], run[j]}, laid) <= crossLaid(run[i:j+1], laid) {
				break
			}
		}
		out = append(out, run[j])
		i = j
	}
	return out
}

// crossLaid counts where path crosses the bands laid.
func crossLaid(path []Point, laid [][]Point) int {
	n := 0
	for _, l := range laid {
		n += crossings(path, l)
	}
	return n
}

// lineClear reports whether the line a-b keeps clear: BandClear (as the
// canvas's edges keep it) from every territory and label, and off the
// hub. A line that starts at from's port (fromPort) may leave from's
// outline, keeping off it by at least 0.3 of its distance from the port, so
// it leaves at a steep angle; likewise one that ends at to's port. One
// that ends at the hub's centre (to nil) may run into the hub.
func (s *lay) lineClear(a, b Point, fromPort, toPort bool, from, to *host) bool {
	cl := s.o.BandClear * 0.9
	intoHub := toPort && to == nil
	n := max(2, int(math.Ceil(dist(a, b)/0.04)))
	for k := 1; k < n; k++ {
		q := lerp(a, b, float64(k)/float64(n))
		for _, h := range s.hosts {
			if insideConvex(grow(h.label, 0.08), q, clearEps) {
				return false
			}
			end, ok := Point{}, false
			switch {
			case fromPort && h == from:
				end, ok = a, true
			case toPort && h == to:
				end, ok = b, true
			}
			if !ok {
				if insideConvex(hexPoly(h.centre, h.rad+cl/cos30), q, clearEps) {
					return false
				}
				continue
			}
			if insideConvex(h.poly, q, clearEps) || polyDist(h.poly, q) < math.Min(cl, 0.3*dist(q, end))-clearEps {
				return false
			}
		}
		if s.hubPoly != nil && !intoHub && insideConvex(silhouette(s.hubC, s.o.HubRadius+cl/cos30, s.o.HubLift), q, clearEps) {
			return false
		}
	}
	return true
}

// clearEps is how near lineClear lets a point come to a shape's outline
// and still call it clear. A line that just touches a corner is then
// clear on every CPU: without it, rounding (arm64 fuses multiply-adds,
// amd64 doesn't) decides, and the layout differs between them.
const clearEps = 1e-6

// polyDist is how far p is from a polygon's outline.
func polyDist(poly []Point, p Point) float64 { return dist(p, nearestOnPoly(poly, p)) }

// portGap is the least distance between two bands' ports on one
// territory.
const portGap = 0.35

// squarePorts moves a straightened band's ends to where its line meets
// its territories square on: from's port to the point of from's outline
// facing the band's far end (see facing), else facing its next turn, and
// to's likewise (to nil: a leg, whose far end is the hub's centre). An
// end moves only if the band, pulled straight again from there, stays
// clear and turns no more often, and the new port keeps portGap from the
// host's other ports.
func (s *lay) squarePorts(path []Point, from, to *host, pa, pb *Port) []Point {
	move := func(path []Point, h, other *host, p *Port) []Point {
		for _, t := range []Point{path[len(path)-1], path[1]} {
			q, k := s.facing(h, t)
			if dist(q, path[0]) < 1e-9 || s.portTaken(h, q) || !s.lineClear(q, path[1], true, len(path) == 2, h, other) {
				continue
			}
			try := s.straighten(append([]Point{q}, path[1:]...), h, other, s.laid)
			if len(try) <= len(path) {
				*p = Port{Host: h.ID, Edge: k, At: q, Normal: edgeNormal(k)}
				return try
			}
		}
		return path
	}
	path = move(path, from, to, pa)
	if to != nil {
		path = reversed(move(reversed(path), to, from, pb))
	}
	s.portsAt[from.ID] = append(s.portsAt[from.ID], pa.At)
	if to != nil {
		s.portsAt[to.ID] = append(s.portsAt[to.ID], pb.At)
	}
	return path
}

// portTaken reports whether q is within portGap of a port on h already.
func (s *lay) portTaken(h *host, q Point) bool {
	for _, o := range s.portsAt[h.ID] {
		if dist(o, q) < portGap {
			return true
		}
	}
	return false
}

// facing is the point of h's outline toward t: where the line from h's
// centre to t leaves it, held to the middle 70% of its edge; if that is
// the label edge, the like point of the edge, the label edge aside,
// facing t most.
func (s *lay) facing(h *host, t Point) (Point, int) {
	d := t.Sub(h.centre)
	far := h.centre.Add(d.Unit().Scale(4 * h.rad))
	k := bestEdge(h, t)
	for e := range 6 {
		if e != labelEdge && segmentsCross(h.centre, far, h.poly[e], h.poly[(e+1)%6]) {
			k = e
		}
	}
	a, b := h.poly[k], h.poly[(k+1)%6]
	u := 0.5
	if x := b.Sub(a); math.Abs(x[0]*d[1]-x[1]*d[0]) > 1e-9 {
		u = crossT(h.centre, d, a, x)
	}
	return lerp(a, b, clamp(u, 0.15, 0.85)), k
}

// crossT is where the line a+u·x meets the line through p along d, as u.
func crossT(p, d, a, x Point) float64 {
	w := a.Sub(p)
	return (d[0]*w[1] - d[1]*w[0]) / (x[0]*d[1] - x[1]*d[0])
}

// reversed is a copy of p, back to front.
func reversed(p []Point) []Point {
	out := make([]Point, len(p))
	for i, q := range p {
		out[len(p)-1-i] = q
	}
	return out
}

// takeLine marks a straightened band's ground on the canvas, as take
// marks a run: the gutter edges its line crosses or runs along, so a band
// laid later may cross it (one such edge) but not run beside it.
func (c *canvas) takeLine(path []Point, band string) {
	var vs []int
	seen := map[int]bool{}
	for i := 0; i+1 < len(path); i++ {
		a, b := path[i], path[i+1]
		lo := Point{math.Min(a[0], b[0]) - 0.6, math.Min(a[1], b[1]) - 0.6}
		hi := Point{math.Max(a[0], b[0]) + 0.6, math.Max(a[1], b[1]) + 0.6}
		for u := range c.keys {
			p := c.point(u)
			if p[0] < lo[0] || p[0] > hi[0] || p[1] < lo[1] || p[1] > hi[1] {
				continue
			}
			for _, v := range c.adj[u] {
				if v < u {
					continue
				}
				q := c.point(v)
				if !segmentsCross(a, b, p, q) && !onSegment(p, a, b, 0.02) && !onSegment(q, a, b, 0.02) {
					continue
				}
				c.usedE[[2]int{u, v}] = band
				for _, w := range []int{u, v} {
					if !seen[w] {
						seen[w] = true
						vs = append(vs, w)
					}
				}
			}
		}
	}
	near := map[int]bool{}
	for _, v := range vs {
		c.usedV[v] = band
		near[v] = true
		for _, w := range c.adj[v] {
			near[w] = true
		}
	}
	for v := range near {
		c.near[v]++
	}
}
