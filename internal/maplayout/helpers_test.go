package maplayout

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"testing"
)

func mustJSON(t *testing.T, r Result) string {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// shuffled is in with every slice permuted by a fixed seed.
func shuffled(in Input, seed uint64) Input {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	out := in
	out.Hosts = append([]Host(nil), in.Hosts...)
	out.Containers = append([]Container(nil), in.Containers...)
	out.Links = append([]Link(nil), in.Links...)
	out.Routes = append([]Route(nil), in.Routes...)
	rng.Shuffle(len(out.Hosts), func(i, j int) { out.Hosts[i], out.Hosts[j] = out.Hosts[j], out.Hosts[i] })
	rng.Shuffle(len(out.Containers), func(i, j int) { out.Containers[i], out.Containers[j] = out.Containers[j], out.Containers[i] })
	rng.Shuffle(len(out.Links), func(i, j int) { out.Links[i], out.Links[j] = out.Links[j], out.Links[i] })
	rng.Shuffle(len(out.Routes), func(i, j int) { out.Routes[i], out.Routes[j] = out.Routes[j], out.Routes[i] })
	for i, l := range out.Links {
		if rng.IntN(2) == 0 {
			out.Links[i].A, out.Links[i].B = l.B, l.A
		}
	}
	return out
}

// samples are points every step along a polyline, its vertices included.
func samples(path []Point, step float64) []Point {
	var out []Point
	for i := 0; i+1 < len(path); i++ {
		n := max(1, int(math.Ceil(dist(path[i], path[i+1])/step)))
		for k := range n {
			out = append(out, lerp(path[i], path[i+1], float64(k)/float64(n)))
		}
	}
	if len(path) > 0 {
		out = append(out, path[len(path)-1])
	}
	return out
}

func onBoundary(p Point, poly []Point, eps float64) bool {
	for i := range poly {
		if onSegment(p, poly[i], poly[(i+1)%len(poly)], eps) {
			return true
		}
	}
	return false
}

func hostByID(r Result) map[string]HostShape {
	m := map[string]HostShape{}
	for _, h := range r.Hosts {
		m[h.ID] = h
	}
	return m
}

func containerByID(r Result) map[string]ContainerShape {
	m := map[string]ContainerShape{}
	for _, c := range r.Containers {
		m[c.ID] = c
	}
	return m
}

func labelPoly(h HostShape) []Point {
	return rectPoly(h.LabelBox[0][0], h.LabelBox[0][1], h.LabelBox[1][0], h.LabelBox[1][1])
}
