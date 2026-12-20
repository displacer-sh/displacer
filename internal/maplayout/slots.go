package maplayout

import (
	"cmp"
	"math"
	"slices"
)

// fillOrder is the order a host's slots fill in, as slot indices over
// rings 0..rings: the centre, then ring after ring, each from the bottom
// right to the top left (by how far a slot lies toward the lower right,
// at 30 degrees, then lower first). It is the same for every host, so a
// machine fills the same way every time, and each extra ring only adds to
// its end.
func fillOrder(rings int) []int {
	pos := spiral(slotCount(rings))
	rank := func(i int) (int, float64, float64) {
		p := pos[i].Point()
		return ringsFor(i + 1), p[0]*cos30 + p[1]*0.5, p[1]
	}
	out := make([]int, len(pos))
	for i := range out {
		out[i] = i
	}
	slices.SortStableFunc(out, func(a, b int) int {
		ra, pa, ya := rank(a)
		rb, pb, yb := rank(b)
		if c := cmp.Compare(ra, rb); c != 0 {
			return c
		}
		if math.Abs(pa-pb) > 1e-9 {
			return cmp.Compare(pb, pa)
		}
		if math.Abs(ya-yb) > 1e-9 {
			return cmp.Compare(yb, ya)
		}
		return cmp.Compare(a, b)
	})
	return out
}

// assignSlots gives every container a slot index on its host. Index i is
// the i-th position of the host's spiral (centre, then ring after ring,
// each from the top, clockwise). A container keeps its Previous index on
// the same host when that index is free (in ID order, the first claim
// wins); the rest take the first free slots in fillOrder, in ID order. So
// adding a container never moves another, and a removed one leaves a hole
// the next arrival fills.
func assignSlots(cs []Container, prev *Placement) map[string]int {
	byHost := map[string][]Container{}
	var order []string
	for _, c := range cs { // cs is in ID order
		if _, ok := byHost[c.Host]; !ok {
			order = append(order, c.Host)
		}
		byHost[c.Host] = append(byHost[c.Host], c)
	}
	out := make(map[string]int, len(cs))
	for _, h := range order {
		taken := map[int]bool{}
		var rest []Container
		for _, c := range byHost[h] {
			if prev != nil {
				if ref, ok := prev.Slots[c.ID]; ok && ref.Host == h && ref.Index >= 0 && !taken[ref.Index] {
					taken[ref.Index] = true
					out[c.ID] = ref.Index
					continue
				}
			}
			rest = append(rest, c)
		}
		top := len(byHost[h])
		for i := range taken {
			top = max(top, i+1)
		}
		order, next := fillOrder(ringsFor(top+len(rest))), 0
		for _, c := range rest {
			for taken[order[next]] {
				next++
			}
			taken[order[next]] = true
			out[c.ID] = order[next]
		}
	}
	return out
}

// hostRings is the ring count a host needs for its highest slot index,
// with more slots than it has containers, at least one ring, and never
// fewer than it had in prev: a container leaving the outer ring leaves a
// hole rather than shrinking the territory under the others. The slot
// more means a host always has a free one, so a container can be dragged
// onto any machine it could be moved to; the ring means an empty machine
// reads as a place with room, the size of one holding a few containers.
func hostRings(cs []Container, slot map[string]int, host string, prev *Placement) int {
	top, count := 0, 0
	for _, c := range cs {
		if c.Host == host {
			top, count = max(top, slot[c.ID]), count+1
		}
	}
	n := max(1, ringsFor(top+1), ringsFor(count+1))
	if prev != nil {
		n = max(n, prev.Hosts[host].Rings)
	}
	return n
}
