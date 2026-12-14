package maplayout

import (
	"math"
	"slices"
)

// trunk is a host's road tree to one band's port: every route over that
// band from that host follows it, so they bundle into one trunk.
type trunk struct {
	port Point
	pv   int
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
	port := b.Ports[end].At
	pv := g.portVertex(port, s.solid(h))
	d, p := g.shortest(map[int]float64{pv: 0}, "trunk|"+k, 0.6*s.o.Wiggle)
	t := &trunk{port: port, pv: pv, dist: d, prev: p}
	s.trunks[k] = t
	return t
}

// tileCorner is corner k of a container's tile.
func (s *lay) tileCorner(c *ContainerShape, k int) Point {
	return c.Centre.Add(polar(s.o.TileRadius, float64(60*k)))
}

// leave is a container's road to its host's trunk: from the tile corner
// nearest the trunk (by road), out to the gutter and along the tree to the
// port's vertex.
func (s *lay) leave(c *ContainerShape, h *host, t *trunk) []Point {
	g := s.gutterOf(h)
	best, bc := math.Inf(1), -1
	cs := g.tileCorners(c.At)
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

// localRoute runs from tile a to tile b on one host through its gutters,
// meandering by the route's own seed.
func (s *lay) localRoute(a, b *ContainerShape, h *host, seed string) []Point {
	g := s.gutterOf(h)
	src := map[int]float64{}
	ca, cb := g.tileCorners(a.At), g.tileCorners(b.At)
	for _, v := range ca {
		src[v] = 0
	}
	d, prev := g.shortest(src, "route|"+seed, 0.6*s.o.Wiggle)
	best, bk := math.Inf(1), -1
	for k := range 6 {
		if v, ok := cb[k]; ok && d[v] < best-1e-12 {
			best, bk = d[v], k
		}
	}
	if bk < 0 {
		return []Point{a.Centre, b.Centre}
	}
	vs := walk(prev, cb[bk])
	slices.Reverse(vs)
	ak := 0
	for k := range 6 {
		if v, ok := ca[k]; ok && v == vs[0] {
			ak = k
			break
		}
	}
	out := []Point{s.tileCorner(a, ak)}
	for _, v := range vs {
		out = append(out, g.point(v))
	}
	return append(out, s.tileCorner(b, bk))
}
