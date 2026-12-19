package maplayout

import "slices"

// The star: a map whose hosts meet at the hub. The hub stands at the
// origin and the hosts stand round it, each on its own side, so every
// leg is short and none crosses another.

// isStar reports whether the hub pulls harder than any host: every host
// reaches the others mostly through it, so the map is laid out round it.
// A hub that asks to be the Centre always makes a star.
func isStar(in Input, af affinity) bool {
	if in.Hub == nil {
		return false
	}
	if in.Hub.Centre {
		return true
	}
	total := map[string]float64{}
	for k, w := range af.pair {
		total[k[0]] += w
		total[k[1]] += w
	}
	hub := total[hubKey]
	for _, h := range in.Hosts {
		if total[h.ID] >= hub {
			return false
		}
	}
	return hub > 0
}

// The six directions round the hub, as indices of latticeDirs.
const (
	dirN, dirNE, dirSE, dirS, dirSW, dirNW = 0, 1, 2, 3, 4, 5
)

// starDirs is the order n hosts of a star take the sides of the hub:
// spread evenly, and each host on a side whose edge faces the hub square
// on. The first (this Mac) stands lower left. Below the hub comes last: a
// host there faces the hub with its label edge, so its leg leaves by an
// edge beside it. Past six hosts the rest take the outer rings as any map
// does.
func starDirs(n int) []int {
	switch n {
	case 1:
		return []int{dirSW}
	case 2:
		return []int{dirSW, dirNE}
	case 3:
		return []int{dirSW, dirN, dirSE}
	case 4:
		return []int{dirSW, dirNE, dirSE, dirNW}
	case 5:
		return []int{dirSW, dirNE, dirSE, dirNW, dirN}
	}
	return []int{dirSW, dirNE, dirSE, dirNW, dirN, dirS}
}

// starCell is h's cell in a star: of the ring-one cells in starDirs(n)
// not taken, the one nearest (by affinity) the hosts already placed, ties
// to the earlier; -1 when all are taken.
func starCell(h *host, n int, cells []Axial, taken map[int]bool, at map[string]Axial, af affinity) int {
	best, bc := 0.0, -1
	for _, d := range starDirs(n) {
		i := slices.Index(cells, latticeDirs[d])
		if i < 0 || taken[i] {
			continue
		}
		cost := 0.0
		for id, a := range at {
			if id != hubKey {
				cost += af.between(h.ID, id) * dist(cells[i].Point(), a.Point())
			}
		}
		if bc < 0 || cost < best-1e-9 {
			best, bc = cost, i
		}
	}
	return bc
}
