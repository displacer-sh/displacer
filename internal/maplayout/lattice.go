package maplayout

import (
	"hash/fnv"
	"math"
	"strconv"
)

// Axial is a position on the slot lattice: one lattice step is one layout
// unit. q steps lower-right (30 degrees), r steps straight down, so the six
// neighbours face the six flat edges of a flat-top tile.
type Axial struct {
	Q int `json:"q"`
	R int `json:"r"`
}

// Add returns a+b.
func (a Axial) Add(b Axial) Axial { return Axial{a.Q + b.Q, a.R + b.R} }

// Point is the axial position's centre in layout units.
func (a Axial) Point() Point {
	return Point{cos30 * float64(a.Q), float64(a.Q)/2 + float64(a.R)}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// hexDist is the number of lattice steps between two positions.
func hexDist(a, b Axial) int {
	dq, dr := a.Q-b.Q, a.R-b.R
	return (absInt(dq) + absInt(dr) + absInt(dq+dr)) / 2
}

// latticeDirs are the six neighbour steps clockwise from the top:
// N, NE, SE, S, SW, NW (y grows down).
var latticeDirs = [6]Axial{{0, -1}, {1, -1}, {1, 0}, {0, 1}, {-1, 1}, {-1, 0}}

// slotCount is the number of slots in a territory of rings 0..r.
func slotCount(r int) int { return 3*r*(r+1) + 1 }

// ringsFor is the smallest ring count whose territory holds n slots.
func ringsFor(n int) int {
	r := 0
	for slotCount(r) < n {
		r++
	}
	return r
}

// ring lists ring k's positions around the origin in fill order: from the
// top, clockwise.
func ring(k int) []Axial {
	if k == 0 {
		return []Axial{{}}
	}
	out := make([]Axial, 0, 6*k)
	at := latticeDirs[0]
	at = Axial{at.Q * k, at.R * k}
	for _, d := range []int{2, 3, 4, 5, 0, 1} { // SE, S, SW, NW, N, NE
		for range k {
			out = append(out, at)
			at = at.Add(latticeDirs[d])
		}
	}
	return out
}

// spiral is the first n positions in fill order: the centre, then ring
// after ring, each from the top, clockwise.
func spiral(n int) []Axial {
	out := make([]Axial, 0, n)
	for k := 0; len(out) < n; k++ {
		out = append(out, ring(k)...)
	}
	return out[:n]
}

// vkey names a gutter vertex: the centre of a lattice triangle, the point
// where three slots' gutters meet. x = X*sqrt(3)/6, y = Y/2.
type vkey struct{ X, Y int }

// cornerDX and cornerDY are the offsets, in vkey units, from a slot's
// centre to the gutter vertex beyond each of its six corners.
var (
	cornerDX = [6]int{2, 1, -1, -2, -1, 1}
	cornerDY = [6]int{0, 1, 1, 0, -1, -1}
)

// corner is the gutter vertex beyond corner c of the slot at a.
func corner(a Axial, c int) vkey {
	return vkey{3*a.Q + cornerDX[c], a.Q + 2*a.R + cornerDY[c]}
}

func (v vkey) point() Point { return Point{float64(v.X) * math.Sqrt(3) / 6, float64(v.Y) / 2} }

// less orders vertices by X, then Y.
func (v vkey) less(w vkey) bool { return v.X < w.X || (v.X == w.X && v.Y < w.Y) }

// hash01 is a value in [0, 1) from an FNV-1a hash of the parts: the same
// parts give the same value on every run and every machine.
func hash01(parts ...string) float64 {
	h := fnv.New64a()
	for _, s := range parts {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	return float64(h.Sum64()>>11) / float64(uint64(1)<<53)
}

func itoa(v int) string { return strconv.Itoa(v) }
