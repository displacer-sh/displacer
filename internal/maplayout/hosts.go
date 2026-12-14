package maplayout

import (
	"cmp"
	"math"
	"slices"
)

// labelEdge is the edge every host's label sits on: the top one (vertex
// 4, upper left, to vertex 5, upper right). It is reserved: no band port
// is put on it, and routes leave a territory only by band ports.
const labelEdge = 4

// host is a territory being laid out.
type host struct {
	Host
	cell     int
	at       Axial
	rings    int
	inr, rad float64
	centre   Point
	poly     []Point
	label    []Point // the label box; nil for the hub
	far      []Point // the label box at its largest, zoomed out
	gut      *gutters
	hub      bool // the hub, placed like a host: no slots, no label
}

// newHubHost is the hub as a thing to place: its silhouette is its
// territory.
func newHubHost(id string, o Options) *host {
	return &host{Host: Host{ID: id}, rad: o.HubRadius, hub: true}
}

// loneInradius is the inradius of a territory of one slot that holds a
// container. Rings+Margin would put its edges' corners on the slot's own
// gutter spokes, so every gutter would leave it through a corner; at this
// size the gutters beyond the spokes cross its edges clear of the corners,
// and it stays smaller than a ring's. An empty host keeps Rings+Margin:
// small, its bands leaving by its corners (see portsOf).
const loneInradius = 1.2

// newHost sizes a host's territory for its rings. A one-slot host that
// isn't empty gets at least loneInradius.
func newHost(h Host, rings int, empty bool, o Options) *host {
	inr := float64(rings) + o.Margin
	if rings == 0 && !empty {
		inr = max(inr, loneInradius)
	}
	return &host{Host: h, rings: rings, inr: inr, rad: inr / cos30}
}

// moveTo stands the host at lattice point a and works out its outline,
// label box and zoomed-out label box there. The hub's outline is its
// silhouette.
func (h *host) moveTo(a Axial, o Options) {
	h.at = a
	h.centre = a.Point()
	if h.hub {
		h.poly = silhouette(h.centre, o.HubRadius, o.HubLift)
		return
	}
	h.poly = hexPoly(h.centre, h.rad)
	l := h.poly[labelEdge]
	h.label = rectPoly(l[0], l[1]-0.06-o.LabelH, l[0]+o.LabelW, l[1]-0.06)
	h.far = rectPoly(l[0], l[1]-0.06-o.LabelFar*o.LabelH, l[0]+o.LabelFar*o.LabelW, l[1]-0.06)
}

// macroCells is the fill order of the coarse grid hosts take their
// directions from: cell 0 the origin, then ring after ring, each ring's
// six corners first (top, lower right, lower left, upper right, bottom,
// upper left: spread before filled), then its other cells clockwise
// from the top.
func macroCells(n int) []Axial {
	out := []Axial{{}}
	for k := 1; len(out) < n; k++ {
		for _, d := range []int{0, 2, 4, 1, 3, 5} {
			out = append(out, Axial{latticeDirs[d].Q * k, latticeDirs[d].R * k})
		}
		for _, a := range ring(k) {
			if !isCorner(a, k) {
				out = append(out, a)
			}
		}
	}
	return out[:n]
}

// isCorner reports whether a is one of ring k's six corners.
func isCorner(a Axial, k int) bool {
	for _, d := range latticeDirs {
		if a.Q == d.Q*k && a.R == d.R*k {
			return true
		}
	}
	return false
}

// placeHosts stands each host, in placement order, at the nearest
// lattice position to the origin, within 20 degrees of its cell's ray,
// where it stands clear (see clearOf) of everything already placed. A
// host with a Previous position stays there if that is still clear, else
// looks outward from it. The hub (if any) stands where it stood before,
// placed straight after the hosts that also did, if that is still clear;
// a new hub is placed straight after the host it is most drawn to (see
// placeHub), so that host stands next to whatever it stood next to and
// the rest gather round the hub, or after every host when it is drawn to
// none (see hubAfter). Nobody is placed before a thing that was placed
// before it, so adding a host moves nothing already on the map.
func placeHosts(order []*host, hub *host, after string, targets []hubPull, prev *Placement, o Options) {
	maxCell := 0
	for _, h := range order {
		maxCell = max(maxCell, h.cell)
	}
	cells := macroCells(maxCell + 1)
	var placed []*host
	hubDone := hub == nil
	_, hubKept := prev.of(hub)
	putHub := func() {
		if hubDone {
			return
		}
		hubDone = true
		if p, ok := prev.of(hub); ok {
			hub.moveTo(p.At, o)
			if clearOf(hub, placed, o) {
				placed = append(placed, hub)
				return
			}
		}
		placeHub(hub, placed, targets, o)
		placed = append(placed, hub)
	}
	for _, h := range order {
		dir := cells[h.cell].Point().Unit()
		start := 0.0
		p, kept := prev.of(h)
		kept = kept && p.Cell == h.cell
		if hubKept && !kept {
			putHub()
		}
		if kept {
			h.moveTo(p.At, o)
			if clearOf(h, placed, o) {
				placed = append(placed, h)
				continue
			}
			start = p.At.Point().Len()
		}
		for reach := 8.0; ; reach *= 2 {
			if a, ok := firstClear(h, dir, start, reach, placed, o); ok {
				h.moveTo(a, o)
				break
			}
			start = reach
		}
		placed = append(placed, h)
		if !hubKept && h.ID == after {
			putHub()
		}
	}
	putHub()
}

// firstClear tries the lattice positions within 20 degrees of dir (any,
// for the origin's own cell) at distances [start, reach), nearest first,
// then nearest the ray, and returns the first where h stands clear.
func firstClear(h *host, dir Point, start, reach float64, placed []*host, o Options) (Axial, bool) {
	type cand struct {
		a      Axial
		d, off float64
	}
	var cs []cand
	n := int(math.Ceil(reach/cos30)) + 1
	for q := -n; q <= n; q++ {
		for r := -2 * n; r <= 2*n; r++ {
			a := Axial{q, r}
			p := a.Point()
			d := p.Len()
			if d < start-1e-9 || d >= reach {
				continue
			}
			off := 0.0
			if dir != (Point{}) && d > 1e-9 {
				off = angDiff(angleOf(p), angleOf(dir))
				if off > math.Pi/9+1e-9 {
					continue
				}
			}
			cs = append(cs, cand{a, d, off})
		}
	}
	slices.SortFunc(cs, func(x, y cand) int {
		return cmp.Or(cmp.Compare(math.Round(x.d*1e6), math.Round(y.d*1e6)), cmp.Compare(x.off, y.off),
			cmp.Compare(x.a.Q, y.a.Q), cmp.Compare(x.a.R, y.a.R))
	})
	for _, c := range cs {
		h.moveTo(c.a, o)
		if clearOf(h, placed, o) {
			return c.a, true
		}
	}
	return Axial{}, false
}

// clearOf reports whether h stands clear of everything placed: HostGap
// between territories, HubGap between a territory and the hub; and every
// label clear of everything, with a little air above and below it (more
// toward the hub) but none asked for beside it.
func clearOf(h *host, placed []*host, o Options) bool {
	const air, hubAir = 0.12, 0.25
	for _, p := range placed {
		gap, a := o.HostGap, air
		if h.hub || p.hub {
			gap, a = o.HubGap, hubAir
		}
		if convexGap(h.poly, p.poly) < gap {
			return false
		}
		if h.label != nil && (convexGap(growY(h.label, a), p.poly) < 0 || p.label != nil && convexGap(growY(h.label, a), p.label) < 0) {
			return false
		}
		if p.label != nil && convexGap(h.poly, growY(p.label, a)) < 0 {
			return false
		}
	}
	return true
}

// of is h's place in a Previous placement.
func (p *Placement) of(h *host) (HostPlace, bool) {
	if p == nil || h == nil {
		return HostPlace{}, false
	}
	if h.hub {
		if p.Hub == nil {
			return HostPlace{}, false
		}
		return *p.Hub, true
	}
	hp, ok := p.Hosts[h.ID]
	return hp, ok
}

// growY is an axis-aligned box (as rectPoly makes it) grown by d above
// and below.
func growY(box []Point, d float64) []Point {
	return rectPoly(box[0][0], box[0][1]-d, box[2][0], box[2][1]+d)
}
