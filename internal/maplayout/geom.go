package maplayout

import "math"

// Point is a position in layout units: x grows to the right, y grows down
// (screen order). It travels as [x, y].
type Point [2]float64

// Add returns p+q.
func (p Point) Add(q Point) Point { return Point{p[0] + q[0], p[1] + q[1]} }

// Sub returns p-q.
func (p Point) Sub(q Point) Point { return Point{p[0] - q[0], p[1] - q[1]} }

// Scale returns p*f.
func (p Point) Scale(f float64) Point { return Point{p[0] * f, p[1] * f} }

// Dot is the dot product.
func (p Point) Dot(q Point) float64 { return p[0]*q[0] + p[1]*q[1] }

// Len is the length of p as a vector.
func (p Point) Len() float64 { return math.Hypot(p[0], p[1]) }

// Unit returns p scaled to length 1, or the zero vector.
func (p Point) Unit() Point {
	l := p.Len()
	if l == 0 {
		return Point{}
	}
	return p.Scale(1 / l)
}

// Perp is p turned a quarter: (x, y) -> (-y, x).
func (p Point) Perp() Point { return Point{-p[1], p[0]} }

func dist(a, b Point) float64 { return a.Sub(b).Len() }

func lerp(a, b Point, u float64) Point { return a.Add(b.Sub(a).Scale(u)) }

func polar(r, deg float64) Point {
	a := deg * math.Pi / 180
	return Point{r * math.Cos(a), r * math.Sin(a)}
}

const cos30 = 0.8660254037844386

// hexPoly is a flat-top regular hexagon: vertex k at angle 60k (k=0 east,
// k=1 lower right, ... k=4 upper left, k=5 upper right). Edge k runs from
// vertex k to vertex k+1 and faces 30+60k degrees.
func hexPoly(c Point, r float64) []Point {
	out := make([]Point, 6)
	for k := range out {
		out[k] = c.Add(polar(r, float64(60*k)))
	}
	return out
}

// edgeNormal is the outward normal of a flat-top hexagon's edge k.
func edgeNormal(k int) Point { return polar(1, float64(30+60*k)) }

// silhouette is a tile's footprint as drawn: its base hexagon swept up by
// lift to its raised top face (the side faces included).
func silhouette(c Point, r, lift float64) []Point {
	a, b := r/2, r*cos30
	return []Point{
		{c[0] + r, c[1]}, {c[0] + a, c[1] + b}, {c[0] - a, c[1] + b}, {c[0] - r, c[1]},
		{c[0] - r, c[1] - lift}, {c[0] - a, c[1] - b - lift}, {c[0] + a, c[1] - b - lift}, {c[0] + r, c[1] - lift},
	}
}

func rectPoly(minX, minY, maxX, maxY float64) []Point {
	return []Point{{minX, minY}, {maxX, minY}, {maxX, maxY}, {minX, maxY}}
}

// convexGap is how far apart two convex polygons are along their best
// separating axis: positive when apart, negative when they overlap. It
// never overstates the true distance.
func convexGap(a, b []Point) float64 {
	best := math.Inf(-1)
	for _, poly := range [][]Point{a, b} {
		for i := range poly {
			n := poly[(i+1)%len(poly)].Sub(poly[i]).Perp().Unit()
			amin, amax := project(a, n)
			bmin, bmax := project(b, n)
			best = math.Max(best, math.Max(bmin-amax, amin-bmax))
		}
	}
	return best
}

// project is the extent of poly along direction n, for separating-axis
// tests.
func project(poly []Point, n Point) (lo, hi float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	for _, p := range poly {
		d := p.Dot(n)
		lo, hi = math.Min(lo, d), math.Max(hi, d)
	}
	return lo, hi
}

// insideConvex reports whether p lies strictly inside a convex polygon, by
// more than eps.
func insideConvex(poly []Point, p Point, eps float64) bool {
	sign := 0.0
	for i := range poly {
		a, b := poly[i], poly[(i+1)%len(poly)]
		e := b.Sub(a)
		c := e[0]*(p[1]-a[1]) - e[1]*(p[0]-a[0])
		d := c / e.Len()
		if math.Abs(d) <= eps {
			return false
		}
		if sign == 0 {
			sign = math.Copysign(1, d)
		} else if sign*d < 0 {
			return false
		}
	}
	return true
}

// segmentHits reports whether segment ab enters a convex polygon.
func segmentHits(a, b Point, poly []Point) bool {
	if insideConvex(poly, a, 0) || insideConvex(poly, b, 0) {
		return true
	}
	for i := range poly {
		if segmentsCross(a, b, poly[i], poly[(i+1)%len(poly)]) {
			return true
		}
	}
	return false
}

// orient is twice the signed area of triangle abc: which side of ab c is
// on.
func orient(a, b, c Point) float64 { return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0]) }

// segmentsCross reports a proper crossing of segments ab and cd. Ends that
// touch, as relayed legs do at the hub's centre, don't cross: an
// orientation within orientEps of zero counts as zero, so rounding (arm64
// fuses multiply-adds, amd64 doesn't) can't make them cross on one CPU and
// not another.
func segmentsCross(a, b, c, d Point) bool {
	d1, d2 := sideOf(orient(c, d, a)), sideOf(orient(c, d, b))
	d3, d4 := sideOf(orient(a, b, c)), sideOf(orient(a, b, d))
	return d1*d2 < 0 && d3*d4 < 0
}

// orientEps is the least orientation that isn't a tie.
const orientEps = 1e-9

// sideOf is the sign of an orientation: -1, 0 within orientEps, or 1.
func sideOf(o float64) int {
	switch {
	case o > orientEps:
		return 1
	case o < -orientEps:
		return -1
	}
	return 0
}

// crossings counts proper crossings between two polylines.
func crossings(p, q []Point) int {
	n := 0
	for i := 0; i+1 < len(p); i++ {
		for j := 0; j+1 < len(q); j++ {
			if segmentsCross(p[i], p[i+1], q[j], q[j+1]) {
				n++
			}
		}
	}
	return n
}

// nearestOnPoly is the point of a polygon's boundary nearest p.
func nearestOnPoly(poly []Point, p Point) Point {
	var best Point
	bd := math.Inf(1)
	for i := range poly {
		a, b := poly[i], poly[(i+1)%len(poly)]
		e := b.Sub(a)
		u := math.Max(0, math.Min(1, p.Sub(a).Dot(e)/e.Dot(e)))
		q := a.Add(e.Scale(u))
		if d := dist(p, q); d < bd {
			bd, best = d, q
		}
	}
	return best
}

// round4 rounds v to 1e-4, and never to -0, which would marshal
// differently from 0 and break byte-identical output.
func round4(v float64) float64 {
	r := math.Round(v*1e4) / 1e4
	if r == 0 {
		return 0
	}
	return r
}

func (p Point) round() Point { return Point{round4(p[0]), round4(p[1])} }

// onSegment reports whether p lies on segment ab, within eps.
func onSegment(p, a, b Point, eps float64) bool {
	e := b.Sub(a)
	u := clamp(p.Sub(a).Dot(e)/e.Dot(e), 0, 1)
	return dist(p, a.Add(e.Scale(u))) <= eps
}
