package maplayout

import (
	"cmp"
	"math"
	"slices"
)

// leg is one half of a relayed band: a host to the hub.
type hubLeg struct {
	band, host string
	angle      float64
}

// planHub gives every relayed leg its own entry: one of the six gutter
// vertices round the hub (corner k at 60k degrees, clockwise from the
// right), or one of m to a corner when there are more than 6(m-1) legs.
// Legs keep their angular order around the hub (so no two cross), and of
// all such assignments the one bending least (the squared angle between a
// leg's host and its entry, summed) wins; ties go to the first rotation.
func planHub(legs []hubLeg, centre Point, ring float64) []HubEntry {
	if len(legs) == 0 {
		return nil
	}
	slices.SortFunc(legs, func(a, b hubLeg) int {
		return cmp.Or(cmp.Compare(a.angle, b.angle), cmp.Compare(a.band, b.band), cmp.Compare(a.host, b.host))
	})
	m := (len(legs) + 5) / 6
	var es []int // corners, m to each, by angle
	for k := range 6 {
		for range m {
			es = append(es, k)
		}
	}
	angle := func(k int) float64 { return float64(k) * math.Pi / 3 }
	cost := func(l hubLeg, k int) float64 { d := angDiff(l.angle, angle(k)); return d * d }
	best, bestPick := math.Inf(1), []int(nil)
	for r := range es {
		c, pick := assignOrdered(legs, len(es), func(i, j int) float64 { return cost(legs[i], es[(j+r)%len(es)]) })
		if c < best-1e-12 {
			best = c
			bestPick = make([]int, len(pick))
			for i, j := range pick {
				bestPick[i] = (j + r) % len(es)
			}
		}
	}
	out := make([]HubEntry, len(legs))
	for i, l := range legs {
		k := es[bestPick[i]]
		n := polar(1, float64(60*k))
		out[i] = HubEntry{Band: l.band, Host: l.host, Corner: k, At: centre.Add(n.Scale(ring)), Normal: n}
	}
	return out
}

// assignOrdered maps n items in order onto k slots in order (an
// increasing injection), minimising the summed cost, by dynamic
// programming. It returns the cost and each item's slot.
func assignOrdered(items []hubLeg, k int, cost func(i, j int) float64) (float64, []int) {
	n := len(items)
	dp := make([][]float64, n+1)
	for i := range dp {
		dp[i] = make([]float64, k+1)
		for j := range dp[i] {
			if i > 0 {
				dp[i][j] = math.Inf(1)
			}
		}
	}
	for i := 1; i <= n; i++ {
		for j := i; j <= k; j++ {
			dp[i][j] = math.Min(dp[i][j-1], dp[i-1][j-1]+cost(i-1, j-1))
		}
	}
	pick := make([]int, n)
	j := k
	for i := n; i > 0; i-- {
		for j > i && dp[i][j] == dp[i][j-1] {
			j--
		}
		pick[i-1] = j - 1
		j--
	}
	return dp[n][k], pick
}

// angleOf is p's angle from the origin, in [0, 2π).
func angleOf(p Point) float64 {
	a := math.Atan2(p[1], p[0])
	if a < 0 {
		a += 2 * math.Pi
	}
	return a
}

// angDiff is the smaller angle between a and b.
func angDiff(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 2*math.Pi)
	return math.Min(d, 2*math.Pi-d)
}
