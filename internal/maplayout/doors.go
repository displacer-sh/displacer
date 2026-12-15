package maplayout

import "math"

// Where a route meets a tile, and where it runs between them. A tile is a
// prism: its base sits on its slot and its top face is lifted by
// TileLift. Between two tiles the ground that shows runs from one's base
// to the other's top face, so every gap that shows is centred half a lift
// above the gutter line between their slots. Routes on a host run on its
// gutters drawn that much higher (lifted), so a road keeps to the middle
// of the gap it is seen in. A route meets a tile square to a wall: a
// lower wall at its base, an upper wall at its top face's edge. Two
// neighbouring tiles join by a bridge straight across the gap between
// them. A gutter costs a little more for each container beside it, and
// much more where a tile leaves no gap to see it in.

const (
	// crowdBeside is what a gutter costs more, per unit of its length, for
	// each container whose wall it runs beside.
	crowdBeside = 0.2
	// crowdHidden is what it costs more where the gap beside that
	// container is too narrow for a road to show.
	crowdHidden = 12.0
	// clearHidden is the least gap between a tile's drawn edge and a
	// lifted gutter for the road there to show.
	clearHidden = 0.04
	// slotApothem is a slot's inradius: how far its gutters run from its centre.
	slotApothem = 0.5
	// wallTie is how much nearer one wall's gutter must be to win: more
	// than the rounding of a Result's points.
	wallTie = 1e-3
)

// crowdOf is the extra cost of a gutter beside each wall of an occupied
// slot (wall w joins corners w and w+1), from the gap between the tile's
// drawn edge and the lifted gutter: half a lift less than the slot leaves
// round its base, scaled by how upright the wall's normal is.
func crowdOf(o Options) [6]float64 {
	ap := o.TileRadius * cos30
	var out [6]float64
	for w := range 6 {
		up := math.Abs(math.Sin(float64(30+60*w) * math.Pi / 180))
		if slotApothem-ap-o.TileLift*up/2 < clearHidden {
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

// door is where a route meets tile a: its corner nearest by road (d),
// ties to the lower corner, and of the two walls at that corner the one
// whose gutter's middle is nearer the road's next point. ok is false
// when no corner of a is on the network.
func door(cs map[int]int, d []float64, next func(v int) Point, a Axial) (w, k int, ok bool) {
	best := math.Inf(1)
	k = -1
	for c := range 6 {
		if v, in := cs[c]; in && d[v] < best-1e-12 {
			best, k = d[v], c
		}
	}
	if k < 0 {
		return 0, 0, false
	}
	return wallAt(k, next(cs[k]), a), k, true
}

// wallAt is the wall at corner k (k-1 or k) whose gutter's middle is
// nearer p. Nearer by less than wallTie is a tie, which goes to wall k-1:
// p may come from a band's path, which is rounded.
func wallAt(k int, p Point, a Axial) int {
	lo, hi := (k+5)%6, k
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

// tiles is how tiles are drawn: their radius and lift.
type tiles struct{ r, lift float64 }

// lifted is a gutter point drawn in the middle of the gap it shows in.
func (t tiles) lifted(p Point) Point { return Point{p[0], p[1] - t.lift/2} }

// meet is where a route meets wall w of the tile in slot a: the point of
// the wall as drawn (the base's edge for a lower wall, the top face's for
// an upper one) square to the lifted middle of the gutter beside it.
func (t tiles) meet(a Axial, w int) Point {
	c := a.Point()
	if w >= 3 {
		c = c.Add(Point{0, -t.lift})
	}
	m := c.Add(polar(t.r*cos30, float64(30+60*w)))
	e := polar(1, float64(60*w+120))
	u := math.Max(-t.r/2, math.Min(t.r/2, t.lifted(gutterMid(a, w)).Sub(m).Dot(e)))
	return m.Add(e.Scale(u))
}

// across is the wall of slot a that faces slot b, if they are neighbours.
func across(a, b Axial) (int, bool) {
	mid := lerp(a.Point(), b.Point(), 0.5)
	for w := range 6 {
		if dist(gutterMid(a, w), mid) < 1e-6 {
			return w, true
		}
	}
	return 0, false
}
