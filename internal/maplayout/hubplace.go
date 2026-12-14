package maplayout

import (
	"cmp"
	"math"
	"slices"
)

// hubRoom is the ground a newly placed hub keeps beyond HubGap, so its
// legs have lanes to come in by from every side.
const hubRoom = 0.5

// hubPull is a point the hub is drawn to, and how hard.
type hubPull struct {
	at Point
	w  float64
}

// hubTargets are where the hub's relayed peers stand with no hub on the
// map, each weighted by its pull to the hub (its relayed links, and one
// more for the host the hub runs on). With no peers every host pulls
// alike, so the hub stands among them.
func hubTargets(hosts []*host, af affinity) []hubPull {
	var out []hubPull
	for _, h := range hosts {
		if w := af.between(hubKey, h.ID); w > 0 {
			out = append(out, hubPull{h.centre, w})
		}
	}
	if len(out) == 0 {
		for _, h := range hosts {
			out = append(out, hubPull{h.centre, 1})
		}
	}
	return out
}

// hubAfter is the host a new hub is placed straight after: the one it
// is most drawn to, the first in placement order on a tie. A hub drawn
// to none ("") is placed after every host: placed early it would stand
// where the hosts gather, between hosts that link to each other, and
// push them apart.
func hubAfter(order []*host, af affinity) string {
	best, id := 0.0, ""
	for _, h := range order {
		if w := af.between(hubKey, h.ID); w > best {
			best, id = w, h.ID
		}
	}
	return id
}

// placeHub stands the hub at the lattice point, clear of everything
// placed (see clearOf, with hubRoom more than HubGap round it), with the
// least sum of weighted distances to its targets: it balances its
// relayed peers rather than sitting beside whichever is busiest. Ties go
// to the point nearer the origin, then by lattice position.
func placeHub(hub *host, placed []*host, targets []hubPull, o Options) {
	lo, hi := Point{-1, -1}, Point{1, 1}
	for _, t := range targets {
		lo = Point{math.Min(lo[0], t.at[0]), math.Min(lo[1], t.at[1])}
		hi = Point{math.Max(hi[0], t.at[0]), math.Max(hi[1], t.at[1])}
	}
	type cand struct {
		a    Axial
		cost float64
	}
	roomy := o
	roomy.HubGap += hubRoom
	for pad := 4.0; ; pad *= 2 {
		var cs []cand
		q0, q1 := int(math.Floor((lo[0]-pad)/cos30)), int(math.Ceil((hi[0]+pad)/cos30))
		for q := q0; q <= q1; q++ {
			r0, r1 := int(math.Floor(lo[1]-pad-float64(q)/2)), int(math.Ceil(hi[1]+pad-float64(q)/2))
			for r := r0; r <= r1; r++ {
				a := Axial{q, r}
				c := 0.0
				for _, t := range targets {
					c += t.w * dist(a.Point(), t.at)
				}
				cs = append(cs, cand{a, math.Round(c*1e6) / 1e6})
			}
		}
		slices.SortFunc(cs, func(x, y cand) int {
			return cmp.Or(cmp.Compare(x.cost, y.cost), cmp.Compare(math.Round(x.a.Point().Len()*1e6), math.Round(y.a.Point().Len()*1e6)),
				cmp.Compare(x.a.Q, y.a.Q), cmp.Compare(x.a.R, y.a.R))
		})
		for _, c := range cs {
			hub.moveTo(c.a, o)
			if clearOf(hub, placed, roomy) {
				return
			}
		}
	}
}
