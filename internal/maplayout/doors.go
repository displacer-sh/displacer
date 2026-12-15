package maplayout

import "math"

// Where a route meets a tile, and how it keeps its distance from the
// others. A route meets a tile at the middle of one of its three lower
// walls, the ones whose faces stand in front, straight out to the gutter
// beside that wall. A gutter costs more for each container beside it, and
// much more where the container's raised top face covers it, so routes
// keep clear of tiles where there is another way.

const (
	// crowdBeside is what a gutter costs more, per unit of its length, for
	// each container whose wall it runs beside.
	crowdBeside = 0.35
	// crowdHidden is what it costs more where that container's tile, as
	// drawn, reaches over the gutter: a road there can't be seen.
	crowdHidden = 4.0
	// clearHidden is how near a tile's drawn edge may come to a gutter's
	// line before the gutter counts as covered.
	clearHidden = 0.04
	// slotApothem is a slot's inradius: how far its gutters run from its centre.
	slotApothem = 0.5
	// wallTie is how much nearer one wall's gutter must be to win: more
	// than the rounding of a Result's points.
	wallTie = 1e-3
)

// crowdOf is the extra cost of a gutter beside each wall of an occupied
// slot (wall w joins corners w and w+1), from how far the tile reaches
// toward it as drawn: its base on the lower walls, and its raised top face
// on the upper ones.
func crowdOf(o Options) [6]float64 {
	ap := o.TileRadius * cos30
	var out [6]float64
	for w := range 6 {
		up := math.Max(0, -math.Sin(float64(30+60*w)*math.Pi/180))
		if slotApothem-(ap+o.TileLift*up) < clearHidden {
			out[w] = crowdHidden
		} else {
			out[w] = crowdBeside
		}
	}
	return out
}

// edgeKey names a gutter edge by its two vertices, lower first.
type edgeKey [2]int

func edgeOf(u, v int) edgeKey { return edgeKey{min(u, v), max(u, v)} }

// crowdEdges is each gutter edge's extra cost on a host whose slots at
// are occupied: rim for a gutter along the outline, and crowd for each
// container beside it.
func (g *gutters) crowdEdges(at []Axial, crowd [6]float64, rim float64) map[edgeKey]float64 {
	out := map[edgeKey]float64{}
	for u, vs := range g.adj {
		for _, v := range vs {
			if u < v && g.rim[u] && g.rim[v] {
				out[edgeOf(u, v)] += rim
			}
		}
	}
	for _, a := range at {
		for w := range 6 {
			u, ok1 := g.idx[corner(a, w)]
			v, ok2 := g.idx[corner(a, (w+1)%6)]
			if ok1 && ok2 {
				out[edgeOf(u, v)] += crowd[w]
			}
		}
	}
	return out
}

// lowCorners are the corners of a tile's lower walls: 0 (right) round to 3 (left).
const lowCorners = 4

// door is where a route meets tile a: the lower corner nearest by road (d),
// and of the lower walls at that corner the one whose gutter's middle is
// nearer the road's next point. ok is false when no lower corner is on the
// network.
func door(cs map[int]int, d []float64, next func(v int) Point, a Axial) (w, k int, ok bool) {
	best := math.Inf(1)
	k = -1
	for c := range lowCorners {
		if v, in := cs[c]; in && d[v] < best-1e-12 {
			best, k = d[v], c
		}
	}
	if k < 0 {
		return 0, 0, false
	}
	return wallAt(k, next(cs[k]), a), k, true
}

// wallAt is the lower wall at lower corner k whose gutter's middle is
// nearer p: corner 0 has only wall 0, corner 3 only wall 2. Nearer by
// less than wallTie is a tie, which goes to the lower wall: p may come
// from a band's path, which is rounded.
func wallAt(k int, p Point, a Axial) int {
	lo, hi := max(k-1, 0), min(k, 2)
	if lo == hi {
		return lo
	}
	if dist(gutterMid(a, hi), p) < dist(gutterMid(a, lo), p)-wallTie {
		return hi
	}
	return lo
}

// gutterMid is the middle of the gutter beside wall w of slot a.
func gutterMid(a Axial, w int) Point {
	return lerp(corner(a, w).point(), corner(a, (w+1)%6).point(), 0.5)
}

// onGutter is whether p lies on the gutter beside wall w of slot a: a
// band's port there is met straight from the wall. The tolerance allows
// for a Result's rounding.
func onGutter(p Point, a Axial, w int) bool {
	return onSegment(p, corner(a, w).point(), corner(a, (w+1)%6).point(), wallTie)
}

// wallMid is the middle of wall w of a tile of radius r at c.
func wallMid(c Point, r float64, w int) Point {
	return c.Add(polar(r*cos30, float64(30+60*w)))
}
