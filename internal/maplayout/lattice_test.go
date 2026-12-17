package maplayout

import (
	"math"
	"slices"
	"testing"
)

// bandTurns counts a band's turns: the points of its path between its
// ends where it changes direction, the hub's centre aside.
func bandTurns(r Result, b Band) int {
	n := 0
	for i := 1; i+1 < len(b.Path); i++ {
		if r.Hub != nil && b.Path[i] == r.Hub.Centre {
			continue
		}
		u, v := b.Path[i].Sub(b.Path[i-1]), b.Path[i+1].Sub(b.Path[i])
		if math.Abs(u[0]*v[1]-u[1]*v[0]) > 1e-6*u.Len()*v.Len() || u.Dot(v) < 0 {
			n++
		}
	}
	return n
}

// Bands run straight and turn only to go round a territory, a label or
// another band: few turns in all, and the small maps none at all.
func TestLayout_Scenarios_BandsRunStraight(t *testing.T) {
	limits := map[string][2]int{ // most turns in all, most on one band
		"two": {0, 0}, "hubbed": {0, 0}, "nowt": {1, 1}, "offline": {1, 1}, "many": {2, 1},
		"fleet8": {2, 1}, "fleet20": {24, 5},
	}
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			turns, most := 0, 0
			for _, b := range r.Bands {
				n := bandTurns(r, b)
				turns, most = turns+n, max(most, n)
				for i := 1; i < len(b.Path); i++ {
					if dist(b.Path[i-1], b.Path[i]) < 1e-6 {
						t.Errorf("%s: repeats the point %v", b.ID, b.Path[i])
					}
				}
			}
			if l, ok := limits[sc.name]; ok && (turns > l[0] || most > l[1]) {
				t.Errorf("bands turn %d times, at most %d on one; want at most %d, %d", turns, most, l[0], l[1])
			}
		})
	}
}

// A container's trail runs where its band runs, or where a band between
// the two hosts would, so it is straight and clear as bands are.
func TestMoveTrail_Scenarios_ClearOfTerritories(t *testing.T) {
	for _, sc := range scenarios() {
		if len(sc.in.Hosts) > 8 {
			continue
		}
		t.Run(sc.name, func(t *testing.T) {
			r := Layout(sc.in, Options{})
			for _, c := range r.Containers {
				for _, h := range r.Hosts {
					if h.ID == c.Host {
						continue
					}
					tr, err := MoveTrail(r, c.ID, h.ID, Options{})
					if err != nil {
						t.Fatal(err)
					}
					for _, p := range samples(tr.Path, 0.05) {
						for _, x := range r.Hosts {
							if insideConvex(x.Polygon, p, 1e-3) {
								t.Fatalf("trail %s>%s enters %s at %v", c.ID, h.ID, x.ID, p)
							}
						}
					}
				}
			}
		})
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
