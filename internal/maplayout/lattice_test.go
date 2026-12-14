package maplayout

import (
	"math"
	"slices"
	"testing"
)

// onLattice reports whether p is a gutter vertex: a corner of some slot,
// checked by trying the six slots it could be a corner of.
func onLattice(p Point) bool {
	x, y := p[0]*6/math.Sqrt(3), p[1]*2
	X, Y := math.Round(x), math.Round(y)
	if math.Abs(x-X) > 2e-3 || math.Abs(y-Y) > 2e-3 {
		return false
	}
	for k := range 6 {
		qx := int(X) - cornerDX[k]
		if qx%3 != 0 {
			continue
		}
		q := qx / 3
		ry := int(Y) - cornerDY[k] - q
		if ry%2 == 0 {
			return true
		}
	}
	return false
}

// alongLattice reports whether ab runs along one of the gutters' three
// edge directions (0, 60 and 120 degrees).
func alongLattice(a, b Point) bool {
	d := b.Sub(a)
	if d.Len() < 1e-9 {
		return false
	}
	ang := math.Mod(math.Atan2(d[1], d[0])*180/math.Pi+360, 60)
	return ang < 0.05 || ang > 59.95
}

func TestLayout_Scenarios_BandsRunOnGutters(t *testing.T) {
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			centre := Point{0.123, 0.456} // not a vertex: no exception
			if r.Hub != nil {
				centre = r.Hub.Centre
			}
			for _, b := range r.Bands {
				checkLatticePath(t, b.ID, b.Path, centre)
			}
			for _, c := range r.Containers {
				for _, h := range r.Hosts {
					if h.ID == c.Host || len(r.Hosts) > 8 {
						continue
					}
					tr, err := MoveTrail(r, c.ID, h.ID, Options{})
					if err != nil {
						t.Fatal(err)
					}
					checkLatticePath(t, "trail "+c.ID+">"+h.ID, tr.Path, centre)
				}
			}
		})
	}
}

// checkLatticePath: every segment along a gutter direction; every point
// but the two ends (on territory edges) and the hub's centre a vertex.
func checkLatticePath(t *testing.T, what string, path []Point, hub Point) {
	t.Helper()
	for i, p := range path {
		if i > 0 && !alongLattice(path[i-1], p) {
			t.Errorf("%s: segment %v-%v is off the gutters' directions", what, path[i-1], p)
		}
		if i > 0 && i < len(path)-1 && p != hub && !onLattice(p) {
			t.Errorf("%s: point %v is not a gutter vertex", what, p)
		}
	}
}

func TestLayout_Scenarios_ChipsClear(t *testing.T) {
	o := DefaultOptions()
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			hub := hubOf(r, o)
			for i, b := range r.Bands {
				box := rectPoly(b.ChipBox[0][0], b.ChipBox[0][1], b.ChipBox[1][0], b.ChipBox[1][1])
				if w, h := b.ChipBox[1][0]-b.ChipBox[0][0], b.ChipBox[1][1]-b.ChipBox[0][1]; math.Abs(w-o.ChipW) > 1e-3 || math.Abs(h-o.ChipH) > 1e-3 {
					t.Errorf("%s: chip box %vx%v", b.ID, w, h)
				}
				for _, h := range r.Hosts {
					far := rectPoly(h.LabelFar[0][0], h.LabelFar[0][1], h.LabelFar[1][0], h.LabelFar[1][1])
					if convexGap(box, labelPoly(h)) < 0 || convexGap(box, far) < 0 || convexGap(box, h.Polygon) < 0 {
						t.Errorf("%s: chip on %s or its label", b.ID, h.ID)
					}
				}
				for _, c := range r.Containers {
					if convexGap(box, silhouette(c.Centre, o.TileRadius, o.TileLift)) < 0 {
						t.Errorf("%s: chip on tile %s", b.ID, c.ID)
					}
				}
				if r.Hub != nil && convexGap(box, hub) < 0 {
					t.Errorf("%s: chip on the hub", b.ID)
				}
				for _, a := range r.Bands[:i] {
					other := rectPoly(a.ChipBox[0][0], a.ChipBox[0][1], a.ChipBox[1][0], a.ChipBox[1][1])
					if convexGap(box, other) < 0 {
						t.Errorf("%s and %s: chips overlap", a.ID, b.ID)
					}
				}
			}
		})
	}
}

// hubOf is the hub's silhouette as laid, or nil.
func hubOf(r Result, o Options) []Point {
	if r.Hub == nil {
		return nil
	}
	return silhouette(r.Hub.Centre, o.HubRadius, o.HubLift)
}

// segKey names a gutter segment by its ends, rounded.
func segKey(a, b Point) [2]Point {
	a, b = a.round(), b.round()
	if b[0] < a[0] || (b[0] == a[0] && b[1] < a[1]) {
		a, b = b, a
	}
	return [2]Point{a, b}
}

// bandMeets counts, over every pair of bands, the gutter segments they
// share (on a honeycomb two runs cross only by sharing one segment) and
// the longest stretch of consecutive segments two bands run together,
// leaving out the hub's surroundings, where relayed legs may share.
func bandMeets(r Result) (shared, longest int) {
	nearHub := func(p Point) bool { return r.Hub != nil && dist(p, r.Hub.Centre) < nearHubCut }
	owner := map[[2]Point][]string{}
	for _, b := range r.Bands {
		for i := 2; i < len(b.Path)-1; i++ {
			if nearHub(b.Path[i-1]) || nearHub(b.Path[i]) {
				continue
			}
			k := segKey(b.Path[i-1], b.Path[i])
			if !slices.Contains(owner[k], b.ID) {
				owner[k] = append(owner[k], b.ID)
			}
		}
	}
	for _, b := range r.Bands {
		run := 0
		for i := 2; i < len(b.Path)-1; i++ {
			if len(owner[segKey(b.Path[i-1], b.Path[i])]) > 1 {
				run++
				if b.ID == owner[segKey(b.Path[i-1], b.Path[i])][0] {
					shared++
				}
			} else {
				run = 0
			}
			longest = max(longest, run)
		}
	}
	return shared, longest
}

// No two bands run together along a gutter (the hub's surroundings
// aside): they only cross, and on a honeycomb a crossing shares one
// segment, so shared segments count crossings, bounded here. Packed fleets
// may also share a short run where one gap between territories is the only
// way for two bands.
func TestLayout_Scenarios_BandsOwnTheirGutters(t *testing.T) {
	limits := map[string][2]int{ // most shared segments, longest run together
		"two": {0, 0}, "nowt": {0, 0}, "offline": {0, 0}, "many": {2, 1},
		"fleet8": {2, 1}, "fleet20": {30, 6},
	}
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			shared, longest := bandMeets(r)
			if l, ok := limits[sc.name]; ok && (shared > l[0] || longest > l[1]) {
				t.Errorf("bands share %d gutter segments, %d in a row; want at most %d, %d", shared, longest, l[0], l[1])
			}
			t.Logf("%s: %d bands share %d segments, at most %d in a row", sc.name, len(r.Bands), shared, longest)
		})
	}
}
