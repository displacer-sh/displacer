package maplayout

import (
	"cmp"
	"math"
	"slices"
)

// hubRoom is the ground a newly placed hub keeps beyond HubGap, so its
// legs have lanes to come in by from every side.
const hubRoom = 0.5

// hubPlan is how the hub is placed: first, at the origin, in a star; else
// straight after the host after (see hubAfter), where it balances its
// targets, keeping its legs off the ties (see placeHub).
type hubPlan struct {
	star    bool
	after   string
	targets []hubPull
	ties    [][2]string
}

// hubPull is a point the hub is drawn to (where host id would stand),
// and how hard.
type hubPull struct {
	id string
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
			out = append(out, hubPull{h.ID, h.centre, w})
		}
	}
	if len(out) == 0 {
		for _, h := range hosts {
			out = append(out, hubPull{h.ID, h.centre, 1})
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
// relayed peers rather than sitting beside whichever is busiest. A point
// above a peer placed already costs more (see overLabel): the peer's leg
// would have to leave round its label; so does one whose leg to a peer
// would cross a territory or a direct link (see unseen). Ties go to the
// point nearer the origin, then by lattice position.
func placeHub(hub *host, placed []*host, plan hubPlan, o Options) {
	targets := plan.targets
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
				c += overLabel(a.Point(), placed, targets) + unseen(a.Point(), placed, plan)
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

// overLabel is what standing at p costs the hub for the peers placed
// already that it would stand above: within 30 degrees of straight up from
// one, near enough that its leg would leave by its label edge's corner and
// bend. Each such peer costs as much as two units of distance.
func overLabel(p Point, placed []*host, targets []hubPull) float64 {
	peer := map[string]bool{}
	for _, t := range targets {
		peer[t.id] = true
	}
	c := 0.0
	for _, h := range placed {
		v := p.Sub(h.centre)
		if peer[h.ID] && !h.hub && v[1] < 0 && math.Abs(v[0]) < -v[1]*math.Tan(math.Pi/6) && v.Len() < h.rad+4 {
			c += 2
		}
	}
	return c
}

// unseen is what standing at p costs the hub for the peers placed already
// it can't reach straight: another territory stands across the line from
// p to the peer, so the peer's leg would have to go round it, or a direct
// link between two hosts placed (one of plan.ties) does, so the leg would
// cross its band. Each costs twice the peer's pull.
func unseen(p Point, placed []*host, plan hubPlan) float64 {
	w := map[string]float64{}
	at := map[string]*host{}
	for _, t := range plan.targets {
		w[t.id] += t.w
	}
	for _, h := range placed {
		at[h.ID] = h
	}
	blocked := func(h *host) bool {
		for _, o := range placed {
			if o != h && !o.hub && segmentHits(p, h.centre, o.poly) {
				return true
			}
		}
		for _, t := range plan.ties {
			a, b := at[t[0]], at[t[1]]
			if a != nil && b != nil && a != h && b != h && segmentsCross(p, h.centre, a.centre, b.centre) {
				return true
			}
		}
		return false
	}
	c := 0.0
	for _, h := range placed {
		if !h.hub && w[h.ID] > 0 && blocked(h) {
			c += 2 * w[h.ID]
		}
	}
	return c
}
