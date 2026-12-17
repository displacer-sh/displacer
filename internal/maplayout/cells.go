package maplayout

import (
	"cmp"
	"math"
	"slices"
)

// affinity is how strongly hosts want to stand near each other: a direct
// or p2p link counts 2, a relayed one 1 (with a hub on the map it pulls
// its ends to the hub instead, by 1 each), and every route between them a
// quarter. The hub (ID hubKey) is pulled toward the host it runs on by 1
// more (see placeHub).
type affinity struct {
	pair map[[2]string]float64
}

// hubKey names the hub among the things placed (a NUL keeps it apart
// from any host ID worth having).
const hubKey = "\x00hub"

// newAffinity weighs how strongly each pair of hosts, and each host and
// the hub, are drawn together: a direct or p2p link counts 2, a relayed
// one 1 (with a hub, 1 to the hub for each end and nothing between them:
// they meet at the hub, not beside each other), a route between them a
// quarter, and the hub's own host 1 to the hub.
func newAffinity(in Input) affinity {
	af := affinity{pair: map[[2]string]float64{}}
	add := func(a, b string, w float64) {
		if a > b {
			a, b = b, a
		}
		af.pair[[2]string{a, b}] += w
	}
	hub := in.Hub != nil
	for _, l := range in.Links {
		switch {
		case l.Kind == LinkRelayed && hub:
			add(l.A, hubKey, 1)
			add(l.B, hubKey, 1)
		case l.Kind == LinkRelayed:
			add(l.A, l.B, 1)
		default:
			add(l.A, l.B, 2)
		}
	}
	host := map[string]string{}
	for _, c := range in.Containers {
		host[c.ID] = c.Host
	}
	for _, r := range in.Routes {
		if a, b := host[r.From], host[r.To]; a != b {
			add(a, b, 0.25)
		}
	}
	if hub && in.Hub.On != "" {
		add(in.Hub.On, hubKey, 1)
	}
	return af
}

// ties are the pairs of hosts a direct or p2p link joins (a pull of 2 or
// more), sorted.
func (af affinity) ties() [][2]string {
	var out [][2]string
	for k, w := range af.pair {
		if w >= 2 && k[0] != hubKey && k[1] != hubKey {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b [2]string) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	return out
}

// between is the pull between a and b, in either order.
func (af affinity) between(a, b string) float64 {
	if a > b {
		a, b = b, a
	}
	return af.pair[[2]string{a, b}]
}

// assignCells gives each host a macro cell. Those with a Previous cell
// still free keep it. The
// rest are placed one at a time: first the first in map order (This
// Mac), then always the one most drawn to those already placed, ties to
// map order. Each takes a free cell of the innermost ring that has one:
// the one nearest (affinity-weighted) to those already placed, ties to
// the lower cell. In a star (see isStar) the hub holds cell 0 and the
// hosts take the cells round it in starCells' order. It returns the
// placement order: those with a Previous first, by cell; then the new
// ones in the order they were given cells.
func assignCells(hosts []*host, prev *Placement, af affinity, star bool) []*host {
	taken := map[int]bool{}
	at := map[string]Axial{}
	if star {
		taken[0], at[hubKey] = true, Axial{}
	}
	var kept, fresh []*host
	for _, h := range hosts {
		if p, ok := prev.of(h); ok && p.Cell >= 0 && !taken[p.Cell] {
			taken[p.Cell] = true
			h.cell = p.Cell
			kept = append(kept, h)
			continue
		}
		fresh = append(fresh, h)
	}
	for i := 1; i < len(kept); i++ {
		for j := i; j > 0 && kept[j].cell < kept[j-1].cell; j-- {
			kept[j], kept[j-1] = kept[j-1], kept[j]
		}
	}
	cells := macroCells(slotCount(ringsFor(len(hosts)+2) + 1))
	for _, h := range kept {
		for len(cells) <= h.cell {
			cells = macroCells(2 * len(cells))
		}
		at[h.ID] = cells[h.cell]
	}
	pull := func(h *host) float64 {
		w := 0.0
		for id := range at {
			w += af.between(h.ID, id)
		}
		return w
	}
	var order []*host
	left := fresh
	for len(left) > 0 {
		bi := 0
		for i, h := range left {
			if len(at) > 0 && pull(h) > pull(left[bi])+1e-9 {
				bi = i
			}
		}
		h := left[bi]
		left = append(left[:bi:bi], left[bi+1:]...)
		h.cell = -1
		if star {
			h.cell = starCell(h, len(hosts), cells, taken, at, af)
		}
		if h.cell < 0 {
			h.cell = bestCell(h, cells, taken, at, af)
		}
		for h.cell < 0 {
			cells = macroCells(2 * len(cells))
			h.cell = bestCell(h, cells, taken, at, af)
		}
		taken[h.cell] = true
		at[h.ID] = cells[h.cell]
		order = append(order, h)
	}
	return append(kept, order...)
}

// bestCell is h's cell: of the innermost ring with a free cell, the free
// cell nearest those placed by affinity; -1 if cells has none free.
func bestCell(h *host, cells []Axial, taken map[int]bool, at map[string]Axial, af affinity) int {
	ring, best, bc := -1, math.Inf(1), -1
	for i, c := range cells {
		if taken[i] {
			continue
		}
		k := hexDist(c, Axial{})
		if ring >= 0 && k > ring {
			break
		}
		ring = k
		cost := 0.0
		for id, a := range at {
			cost += af.between(h.ID, id) * dist(c.Point(), a.Point())
		}
		if cost < best-1e-9 {
			best, bc = cost, i
		}
	}
	return bc
}
