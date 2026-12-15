package maplayout

import "math"

// Where a route meets a tile, and how it keeps its distance from the
// others. A route meets a tile at the middle of one of its three lower
// walls, the ones whose faces stand in front, or of a wall on the
// territory's outline, straight out to the gutter beside that wall. A gutter costs more for each container beside it, and
// much more where the container's raised top face covers it, so routes
// keep clear of tiles where there is another way.

const (
	// crowdBeside is what a gutter costs more, per unit of its length, for
	// each container whose wall it runs beside.
	crowdBeside = 0.35
	// crowdHidden is what it costs more where that container's tile, as
	// drawn, reaches over the gutter: a road there can't be seen.
	crowdHidden = 12.0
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

// doorWalls is which walls of a tile a route may meet it at: its lower walls,
// whose faces stand in front, and any wall on the territory's outline,
// which faces out with nothing beyond it.
type doorWalls [6]bool

// opensOf is the walls a route may meet the tile with corners cs at.
func (g *gutters) opensOf(cs map[int]int) doorWalls {
	o := doorWalls{true, true, true}
	for w := 3; w < 6; w++ {
		u, ok1 := cs[w]
		v, ok2 := cs[(w+1)%6]
		o[w] = ok1 && ok2 && g.rim[u] && g.rim[v]
	}
	return o
}

// at is whether corner k is the end of an open wall.
func (o doorWalls) at(k int) bool { return o[(k+5)%6] || o[k] }

// door is where a route meets tile a: the corner of an open wall nearest
// by road (d), ties to the lower corner, and of the open walls at that
// corner the one whose gutter's middle is nearer the road's next point.
// ok is false when no such corner is on the network.
func door(cs map[int]int, o doorWalls, d []float64, next func(v int) Point, a Axial) (w, k int, ok bool) {
	best := math.Inf(1)
	k = -1
	for c := range 6 {
		if v, in := cs[c]; in && o.at(c) && d[v] < best-1e-12 {
			best, k = d[v], c
		}
	}
	if k < 0 {
		return 0, 0, false
	}
	return wallAt(k, o, next(cs[k]), a), k, true
}

// wallAt is the open wall at corner k whose gutter's middle is nearer p:
// of walls k-1 and k, the one open, or if both are, the nearer. Nearer by
// less than wallTie is a tie, which goes to wall k-1: p may come from a
// band's path, which is rounded.
func wallAt(k int, o doorWalls, p Point, a Axial) int {
	lo, hi := (k+5)%6, k
	switch {
	case !o[lo]:
		return hi
	case !o[hi]:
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
