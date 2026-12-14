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
	idx := func(rd *Roads) map[[2]int]int {
		m := map[[2]int]int{}
		for i, v := range rd.Vertices {
			m[v] = i
		}
		return m
	}
	vpt := func(v [2]int) Point { return vkey{v[0], v[1]}.point() }
	corners := func(rd *Roads, a Axial) map[int]int {
		m, out := idx(rd), map[int]int{}
		for c := range 6 {
			k := corner(a, c)
			if i, ok := m[[2]int{k.X, k.Y}]; ok {
				out[c] = i
			}
		}
		return out
	}
	tile := func(a Axial, k int) Point { return a.Point().Add(polar(res.Units.TileRadius, float64(60*k))) }
	shortest := func(rd *Roads, src []int, seed string) ([]float64, []int) {
		g := &gutters{adj: rd.Adj}
		for _, v := range rd.Vertices {
			g.keys = append(g.keys, vkey{v[0], v[1]})
		}
		s := map[int]float64{}
		for _, v := range src {
			s[v] = 0
		}
		return g.shortest(s, seed, rd.Noise)
	}
	leave := func(ref SlotRef, band string) []Point {
		rd := hosts[ref.Host].Roads
		d, prev := shortest(rd, []int{rd.Ports[band]}, "trunk|"+band+"|"+ref.Host)
		cs, best, bc := corners(rd, axial(ref)), math.Inf(1), -1
		for k := range 6 {
			if v, ok := cs[k]; ok && d[v] < best-1e-12 {
				best, bc = d[v], k
			}
		}
		out := []Point{tile(axial(ref), bc)}
		for _, v := range walk(prev, cs[bc]) {
			out = append(out, vpt(rd.Vertices[v]))
		}
		return out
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
			rd := hosts[a.Host].Roads
			ca, cb := corners(rd, axial(a)), corners(rd, axial(b))
			var src []int
			for _, v := range ca {
				src = append(src, v)
			}
			d, prev := shortest(rd, src, "route|"+routeID(r))
			best, bk := math.Inf(1), -1
			for k := range 6 {
				if v, ok := cb[k]; ok && d[v] < best-1e-12 {
					best, bk = d[v], k
				}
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
			p := []Point{tile(axial(a), ak)}
			for _, v := range vs {
				p = append(p, vpt(rd.Vertices[v]))
			}
			out[routeID(r)] = [2][]Point{append(p, tile(axial(b), bk))}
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
		from, in := leave(a, band.ID), leave(b, band.ID)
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
					if free < 0 || !h.Online {
						continue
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
