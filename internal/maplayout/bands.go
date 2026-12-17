package maplayout

import (
	"cmp"
	"math"
	"slices"
)

// chipAt is where a band's chip sits: the first clear spot, trying spots
// along the band from its middle outward (the hub's stretch left out),
// each on the band itself (it reads as the band's tag), then beside the
// band on the side away from the hub, then the other side (clear of
// labels even as drawn zoomed out, LabelFar times bigger). Failing that,
// it tries the same spots further off the band, and then the clear spot
// nearest the band's middle, up to four units off. Clear means the chip's
// box keeps off every territory, label, the hub and the chips already
// placed. With no clear spot it sits on the band's middle.
func (s *lay) chipAt(path []Point, placed [][]Point) Point {
	var segs [][2]Point
	total := 0.0
	for i := 0; i+1 < len(path); i++ {
		a, b := path[i], path[i+1]
		if s.hubPoly != nil && (a == s.hubC || b == s.hubC) {
			// the stretch into the hub, clipped to the ground outside it
			cut := s.o.HubRadius + 0.3
			if dist(a, b) <= cut+0.1 {
				continue
			}
			if a == s.hubC {
				a = lerp(s.hubC, b, cut/dist(a, b))
			} else {
				b = lerp(s.hubC, a, cut/dist(a, b))
			}
		}
		segs = append(segs, [2]Point{a, b})
		total += dist(a, b)
	}
	at := func(u float64) Point {
		for _, sg := range segs {
			l := dist(sg[0], sg[1])
			if u <= l {
				return lerp(sg[0], sg[1], u/l)
			}
			u -= l
		}
		return segs[len(segs)-1][1]
	}
	if len(segs) == 0 {
		return lerp(path[0], path[len(path)-1], 0.5)
	}
	mid := at(total / 2)
	const step = 0.12
	for _, extra := range []float64{0, 0.2, 0.4, 0.7, 1} {
		for k := 0; float64(k)*step <= total/2; k++ {
			for _, sg := range []float64{1, -1} {
				if k == 0 && sg < 0 {
					continue
				}
				u := total/2 + sg*float64(k)*step
				p := at(u)
				dir := at(math.Min(total, u+0.45)).Sub(at(math.Max(0, u-0.45))).Unit()
				n := dir.Perp()
				if p.Add(n).Len() < p.Sub(n).Len() {
					n = n.Scale(-1)
				}
				off := math.Abs(n[0])*s.o.ChipW/2 + math.Abs(n[1])*s.o.ChipH/2 + 0.1 + extra
				qs := []Point{p.Add(n.Scale(off)), p.Sub(n.Scale(off))}
				if extra == 0 {
					qs = []Point{p, qs[0], qs[1]}
				}
				for _, q := range qs {
					if s.chipClear(s.chipBox(q), placed) {
						return q
					}
				}
			}
		}
	}
	var cs []Point
	for i := -20; i <= 20; i++ {
		for j := -20; j <= 20; j++ {
			cs = append(cs, mid.Add(Point{0.2 * float64(i), 0.2 * float64(j)}))
		}
	}
	slices.SortStableFunc(cs, func(a, b Point) int { return cmp.Compare(dist(a, mid), dist(b, mid)) })
	for _, q := range cs {
		if s.chipClear(s.chipBox(q), placed) {
			return q
		}
	}
	return mid
}

// chipBox is the box a chip centred at p must keep clear.
func (s *lay) chipBox(p Point) []Point {
	w, h := s.o.ChipW/2, s.o.ChipH/2
	return rectPoly(p[0]-w, p[1]-h, p[0]+w, p[1]+h)
}

// chipClear reports whether a chip's box keeps its distance from every
// territory, every label as drawn zoomed out, and the chips already
// placed.
func (s *lay) chipClear(box []Point, placed [][]Point) bool {
	for _, h := range s.hosts {
		if convexGap(box, h.poly) < 0.08 || convexGap(box, h.far) < 0.06 {
			return false
		}
	}
	for _, o := range placed {
		if convexGap(box, o) < 0.06 {
			return false
		}
	}
	return s.hubPoly == nil || convexGap(box, s.hubPoly) > 0.1
}
