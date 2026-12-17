package maplayout

import (
	"cmp"
	"encoding/json"
	"math"
	"slices"
	"testing"
)

// relayRoutes re-lays every route from a Result's Roads alone, as a client
// would after moving containers (at gives each container's host and slot).
func relayRoutes(res Result, routes []Route, at map[string]SlotRef) map[string][2][]Point {
	hosts := hostByID(res)
	axial := func(ref SlotRef) Axial { return hosts[ref.Host].Slots[ref.Index].At }
	nets := map[string]*gutters{}
	net := func(h string) *gutters {
		if g, ok := nets[h]; ok {
			return g
		}
		rd := hosts[h].Roads
		g := &gutters{adj: rd.Adj, idx: map[vkey]int{}, rim: make([]bool, len(rd.Vertices))}
		for _, i := range rd.Rim {
			g.rim[i] = true
		}
		for i, v := range rd.Vertices {
			g.keys = append(g.keys, vkey{v[0], v[1]})
			g.idx[vkey{v[0], v[1]}] = i
		}
		nets[h] = g
		return g
	}
	ids := make([]string, 0, len(at))
	for id := range at {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	crowd := func(h string) map[edgeKey]float64 {
		var occ []Axial
		for _, id := range ids {
			if at[id].Host == h {
				occ = append(occ, axial(at[id]))
			}
		}
		return net(h).crowdEdges(occ, hosts[h].Roads.Crowd, hosts[h].Roads.RimCost)
	}
	r := res.Units.TileRadius
	tl := tiles{r, res.Units.TileLift}
	tileCorner := func(a Axial, k int) Point { return a.Point().Add(polar(r, float64(60*k))) }
	leave := func(ref SlotRef, band Band) []Point {
		rd, g, a := hosts[ref.Host].Roads, net(ref.Host), axial(ref)
		from := map[int]float64{}
		for _, v := range rd.Ports[band.ID] {
			from[v] = 0
		}
		d, prev := g.shortest(from, "trunk|"+band.ID+"|"+ref.Host, rd.Noise, crowd(ref.Host))
		port := band.Path[0]
		if band.A != ref.Host {
			port = band.Path[len(band.Path)-1]
		}
		next := func(v int) Point {
			if prev[v] >= 0 {
				return g.point(prev[v])
			}
			return port
		}
		cs := g.tileCorners(a)
		w, k, ok := door(cs, d, next, a)
		var out []Point
		if ok {
			out = []Point{tl.meet(a, w), tl.lifted(gutterMid(a, w))}
			if onGutter(port, a, w) {
				return out
			}
			vs := walk(prev, cs[k])
			for i, v := range vs {
				if i == len(vs)-1 && dist(g.point(v), port) < wallTie {
					break
				}
				out = append(out, tl.lifted(g.point(v)))
			}
			return out
		}
		best := math.Inf(1)
		for c := range 6 {
			if v, in := cs[c]; in && d[v] < best-1e-12 {
				best, k = d[v], c
			}
		}
		out = []Point{tileCorner(a, k)}
		for _, v := range walk(prev, cs[k]) {
			out = append(out, g.point(v))
		}
		return out
	}
	local := func(ra, rb SlotRef, seed string) []Point {
		rd, g, a, b := hosts[ra.Host].Roads, net(ra.Host), axial(ra), axial(rb)
		if w, ok := across(a, b); ok {
			return []Point{tl.meet(a, w), tl.meet(b, (w+3)%6)}
		}
		ca, cb := g.tileCorners(a), g.tileCorners(b)
		src := map[int]float64{}
		for _, v := range ca {
			src[v] = 0
		}
		d, prev := g.shortest(src, "route|"+seed, rd.Noise, crowd(ra.Host))
		next := func(v int) Point {
			if prev[v] >= 0 {
				return g.point(prev[v])
			}
			return a.Point()
		}
		wb, kb, _ := door(cb, d, next, b)
		vs := walk(prev, cb[kb])
		slices.Reverse(vs)
		ak := 0
		for c := range 6 {
			if v, ok := ca[c]; ok && v == vs[0] {
				ak = c
				break
			}
		}
		far := gutterMid(b, wb)
		if len(vs) > 1 {
			far = g.point(vs[1])
		}
		wa := wallAt(ak, far, a)
		p := []Point{tl.meet(a, wa), tl.lifted(gutterMid(a, wa))}
		for _, v := range vs {
			p = append(p, tl.lifted(g.point(v)))
		}
		return append(p, tl.lifted(gutterMid(b, wb)), tl.meet(b, wb))
	}
	bands := map[string]Band{}
	for _, b := range res.Bands {
		bands[b.ID] = b
	}
	rs := slices.DeleteFunc(slices.Clone(routes), func(r Route) bool {
		_, a := at[r.From]
		_, b := at[r.To]
		return !a || !b || r.From == r.To
	})
	slices.SortFunc(rs, func(a, b Route) int { return compareRoute(a, b) })
	lanes := map[string][]string{}
	for _, r := range rs {
		if a, b := at[r.From].Host, at[r.To].Host; a != b {
			lanes[pairID(a, b)] = append(lanes[pairID(a, b)], routeID(r))
		}
	}
	out := map[string][2][]Point{}
	for _, r := range rs {
		a, b := at[r.From], at[r.To]
		if a.Host == b.Host {
			out[routeID(r)] = [2][]Point{local(a, b, routeID(r))}
			continue
		}
		band, ok := bands[pairID(a.Host, b.Host)]
		if !ok {
			continue
		}
		ls := lanes[band.ID]
		i, n, gap := slices.Index(ls, routeID(r)), len(ls), 0.0
		if n > 1 {
			gap = math.Min(0.035, res.Units.BandWidth*0.8/float64(n-1))
		}
		mid, core := offsetPath(band.Path, (float64(i)-float64(n-1)/2)*gap), slices.Clone(band.Path)
		if band.A != a.Host {
			slices.Reverse(mid)
			slices.Reverse(core)
		}
		from, in := leave(a, band), leave(b, band)
		slices.Reverse(in)
		path := append(append(slices.Clone(from), mid...), in...)
		out[routeID(r)] = [2][]Point{path, append(append(from, core...), in...)}
	}
	return out
}

func compareRoute(a, b Route) int {
	return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To))
}

func samePath(a, b []Point) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if dist(a[i], b[i]) > 3e-4 {
			return false
		}
	}
	return true
}

// checkRelaid asserts that routes re-laid from base's Roads with the
// containers where want has them are want's routes.
func checkRelaid(t *testing.T, what string, base, want Result, routes []Route) {
	t.Helper()
	got := relayRoutes(base, routes, want.Placement.Slots)
	for _, rp := range want.Routes {
		g, ok := got[rp.ID]
		if rp.Unrouted != !ok {
			t.Errorf("%s: %s unrouted %v, re-laid %v", what, rp.ID, rp.Unrouted, ok)
			continue
		}
		if ok && (!samePath(g[0], rp.Path) || !samePath(g[1], rp.Rest)) {
			t.Errorf("%s: %s re-laid differs from the layout", what, rp.ID)
		}
	}
}

func TestRoads_Moves_RelaidRoutesMatchLayout(t *testing.T) {
	o := Options{Roads: true}
	for _, sc := range scenarios() {
		if len(sc.in.Hosts) < 2 || len(sc.in.Containers) > 40 {
			continue
		}
		t.Run(sc.name, func(t *testing.T) {
			base := Layout(sc.in, o)
			checkRelaid(t, "as laid", base, base, sc.in.Routes)
			fixed := func(r Result) string {
				r.Hosts = slices.Clone(r.Hosts)
				for i := range r.Hosts {
					r.Hosts[i].Slots = nil
				}
				b, _ := json.Marshal([]any{r.Hosts, r.Bands, r.Hub})
				return string(b)
			}
			stride := max(1, len(sc.in.Containers)/6) // every container in the small ones, a spread in the big
			for ci, c := range sc.in.Containers {
				if ci%stride != 0 {
					continue
				}
				for _, h := range base.Hosts {
					free := slices.IndexFunc(h.Slots, func(s Slot) bool { return s.Container == "" })
					if free < 0 || !h.Online || held(base, h.ID)+1 == len(h.Slots) {
						continue // no room, or the arrival fills the last free slot and the territory grows
					}
					in := sc.in
					in.Containers = slices.Clone(sc.in.Containers)
					in.Containers[ci].Host = h.ID
					prev := base.Placement
					prev.Slots = map[string]SlotRef{}
					for k, v := range base.Placement.Slots {
						prev.Slots[k] = v
					}
					prev.Slots[c.ID] = SlotRef{Host: h.ID, Index: free}
					in.Previous = &prev
					moved := Layout(in, o)
					what := c.ID + " to " + h.ID
					if fixed(moved) != fixed(base) {
						t.Errorf("%s: territories, bands or hub changed", what)
					}
					checkRelaid(t, what, base, moved, sc.in.Routes)
				}
			}
		})
	}
}
