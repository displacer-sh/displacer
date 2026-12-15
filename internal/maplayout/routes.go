package maplayout

import (
	"math"
	"slices"
)

// trunk is a host's road tree to one band's port: every route over that
// band from that host follows it, so they bundle into one trunk.
type trunk struct {
	port Point
	src  []int // the vertices the tree is rooted at
	dist []float64
	prev []int
}

// gutterOf is h's gutter network, built on first use.
func (s *lay) gutterOf(h *host) *gutters {
	if h.gut == nil {
		h.gut = buildGutters(h)
	}
	return h.gut
}

// solid is every slot's silhouette on a host, empty or full.
func (s *lay) solid(h *host) [][]Point {
	var out [][]Point
	for _, a := range spiral(slotCount(h.rings)) {
		out = append(out, silhouette(h.at.Add(a).Point(), s.o.TileRadius, s.o.TileLift))
	}
	return out
}

// trunkOf is the shortest-path tree from band b's port on h through h's
// gutters, built once per band and host, so every route leaving h by b
// follows it and they bundle.
func (s *lay) trunkOf(h *host, b *Band, end int) *trunk {
	k := b.ID + "|" + h.ID
	if t, ok := s.trunks[k]; ok {
		return t
	}
	g := s.gutterOf(h)
	port := b.Ports[end]
	src := g.portSources(port.At, port.Normal, s.solid(h), s.solidPadded(h))
	from := map[int]float64{}
	for _, v := range src {
		from[v] = 0
	}
	d, p := g.shortest(from, "trunk|"+k, 0.6*s.o.Wiggle, s.crowdOn(h))
	t := &trunk{port: port.At, src: src, dist: d, prev: p}
	s.trunks[k] = t
	return t
}

// crowdOn is the extra cost of each of h's gutters for the containers
// beside it.
func (s *lay) crowdOn(h *host) map[edgeKey]float64 {
	return s.gutterOf(h).crowdEdges(s.occupied[h.ID], crowdOf(s.o), rimCost)
}

// solidPadded is every slot's silhouette on a host grown by a margin: a
// port's straight run keeps that far from tiles where it can.
func (s *lay) solidPadded(h *host) [][]Point {
	var out [][]Point
	for _, a := range spiral(slotCount(h.rings)) {
		out = append(out, silhouette(h.at.Add(a).Point(), s.o.TileRadius+portPad, s.o.TileLift))
	}
	return out
}

// tileCorner is corner k of a container's tile.
func (s *lay) tileCorner(c *ContainerShape, k int) Point {
	return c.Centre.Add(polar(s.o.TileRadius, float64(60*k)))
}

// leave is a container's road to its host's trunk: from the wall that
// faces the trunk, straight out to the gutter, and along the tree to the
// port's vertex, all lifted into the gaps; where the tree's root is the
// port itself, the road runs on to the port from the vertex before it.
func (s *lay) leave(c *ContainerShape, h *host, t *trunk) []Point {
	g := s.gutterOf(h)
	tl := tiles{s.o.TileRadius, s.o.TileLift}
	cs := g.tileCorners(c.At)
	next := func(v int) Point {
		if t.prev[v] >= 0 {
			return g.point(t.prev[v])
		}
		return t.port
	}
	w, k, ok := door(cs, t.dist, next, c.At)
	if !ok {
		return s.leaveByCorner(c, g, cs, t)
	}
	out := []Point{tl.meet(c.At, w), tl.lifted(gutterMid(c.At, w))}
	if onGutter(t.port, c.At, w) {
		return out
	}
	vs := walk(t.prev, cs[k])
	for i, v := range vs {
		if i == len(vs)-1 && dist(g.point(v), t.port) < wallTie {
			break
		}
		out = append(out, tl.lifted(g.point(v)))
	}
	return out
}

// leaveByCorner is leave for a tile none of whose lower corners is on the
// network: from its corner nearest the trunk.
func (s *lay) leaveByCorner(c *ContainerShape, g *gutters, cs map[int]int, t *trunk) []Point {
	best, bc := math.Inf(1), -1
	for k := range 6 {
		if v, ok := cs[k]; ok && t.dist[v] < best-1e-12 {
			best, bc = t.dist[v], k
		}
	}
	if bc < 0 {
		return []Point{c.Centre}
	}
	out := []Point{s.tileCorner(c, bc)}
	for _, v := range walk(t.prev, cs[bc]) {
		out = append(out, g.point(v))
	}
	return out
}

// layRoutes draws every route: inside one territory through its gutters;
// between two, out to the band's port, along the band in the route's
// lane, and in from the far port.
func (s *lay) layRoutes(routes []Route, cs map[string]*ContainerShape, bands map[string]*Band) []RoutePath {
	s.occupied = occupiedOf(cs)
	lanes := map[string][]string{}
	for _, r := range routes {
		a, b := cs[r.From], cs[r.To]
		if a.Host != b.Host {
			id := pairID(a.Host, b.Host)
			lanes[id] = append(lanes[id], routeID(r))
		}
	}
	out := make([]RoutePath, 0, len(routes))
	for _, r := range routes {
		a, b := cs[r.From], cs[r.To]
		rp := RoutePath{ID: routeID(r), From: r.From, To: r.To}
		if a.Host == b.Host {
			rp.Local = true
			rp.Path = s.localRoute(a, b, s.byID[a.Host], rp.ID)
			out = append(out, rp)
			continue
		}
		band, ok := bands[pairID(a.Host, b.Host)]
		if !ok {
			rp.Unrouted = true
			out = append(out, rp)
			continue
		}
		ls := lanes[band.ID]
		i := slices.Index(ls, rp.ID)
		n := len(ls)
		gap := 0.0
		if n > 1 {
			gap = math.Min(0.035, s.o.BandWidth*0.8/float64(n-1))
		}
		rp.Band, rp.Lane = band.ID, i
		rp.Offset = (float64(i) - float64(n-1)/2) * gap
		mid, core := offsetPath(band.Path, rp.Offset), slices.Clone(band.Path)
		ea, eb := 0, 1
		if band.A != a.Host {
			ea, eb = 1, 0
			slices.Reverse(mid)
			slices.Reverse(core)
		}
		ha, hb := s.byID[a.Host], s.byID[b.Host]
		in := s.leave(b, hb, s.trunkOf(hb, band, eb))
		slices.Reverse(in)
		from := s.leave(a, ha, s.trunkOf(ha, band, ea))
		rp.Path = append(append(slices.Clone(from), mid...), in...)
		rp.Rest = append(append(from, core...), in...)
		out = append(out, rp)
	}
	return out
}

// localRoute runs from tile a to tile b on one host: straight across the
// gap between them if they are neighbours, else through its gutters,
// meandering by the route's own seed, from a wall of one to a wall of the
// other, lifted into the gaps.
func (s *lay) localRoute(a, b *ContainerShape, h *host, seed string) []Point {
	tl := tiles{s.o.TileRadius, s.o.TileLift}
	if w, ok := across(a.At, b.At); ok {
		return []Point{tl.meet(a.At, w), tl.meet(b.At, (w+3)%6)}
	}
	g := s.gutterOf(h)
	ca, cb := g.tileCorners(a.At), g.tileCorners(b.At)
	src := map[int]float64{}
	for _, v := range ca {
		src[v] = 0
	}
	d, prev := g.shortest(src, "route|"+seed, 0.6*s.o.Wiggle, s.crowdOn(h))
	next := func(v int) Point {
		if prev[v] >= 0 {
			return g.point(prev[v])
		}
		return a.Centre
	}
	wb, kb, ok := door(cb, d, next, b.At)
	if !ok {
		return []Point{a.Centre, b.Centre}
	}
	vs := walk(prev, cb[kb])
	slices.Reverse(vs)
	ak := 0
	for c := range 6 {
		if v, ok := ca[c]; ok && v == vs[0] {
			ak = c
			break
		}
	}
	far := gutterMid(b.At, wb)
	if len(vs) > 1 {
		far = g.point(vs[1])
	}
	wa := wallAt(ak, far, a.At)
	out := []Point{tl.meet(a.At, wa), tl.lifted(gutterMid(a.At, wa))}
	for _, v := range vs {
		out = append(out, tl.lifted(g.point(v)))
	}
	return append(out, tl.lifted(gutterMid(b.At, wb)), tl.meet(b.At, wb))
}

// occupiedOf is each host's occupied slots, in a fixed order.
func occupiedOf(cs map[string]*ContainerShape) map[string][]Axial {
	ids := make([]string, 0, len(cs))
	for id := range cs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := map[string][]Axial{}
	for _, id := range ids {
		c := cs[id]
		out[c.Host] = append(out[c.Host], c.At)
	}
	return out
}
