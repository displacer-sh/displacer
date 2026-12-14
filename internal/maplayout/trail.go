package maplayout

import (
	"fmt"
	"math"
	"slices"
)

// CellWidth is a canvas cell's flat-to-flat width in layout units. The
// canvas grid is pointy-top cells, four to a slot step, so every slot
// centre is a cell centre: slot (q, r) is cell (4q-4r, 4q+8r).
const CellWidth = 0.14433756729740643 // 1 / (4*sqrt(3))

// CellCentre is a canvas cell's centre.
func CellCentre(a Axial) Point {
	return Point{CellWidth * (float64(a.Q) + float64(a.R)/2), 0.125 * float64(a.R)}
}

// CellAt is the canvas cell holding p.
func CellAt(p Point) Axial {
	r := p[1] / 0.125
	q := p[0]/CellWidth - r/2
	x, z := q, r
	y := -x - z
	rx, ry, rz := math.Round(x), math.Round(y), math.Round(z)
	dx, dy, dz := math.Abs(rx-x), math.Abs(ry-y), math.Abs(rz-z)
	switch {
	case dx > dy && dx > dz:
		rx = -ry - rz
	case dy <= dz:
		rz = -rx - ry
	}
	return Axial{int(rx), int(rz)}
}

// Trail is what a moving container paints: canvas cells outside every
// territory, in order from the source host's port to the destination
// host's. Inside the hosts a client shows only the ends (the slot left,
// the slot landing).
type Trail struct {
	Container string  `json:"container"`
	From      string  `json:"from"`
	To        string  `json:"to"`
	Band      string  `json:"band,omitempty"`
	Ports     [2]Port `json:"ports"`
	Path      []Point `json:"path"`
	Cells     []Axial `json:"cells"`
}

// MoveTrail is the trail of container moving to host to, on a laid-out
// map. It follows the band between the two hosts when there is one (so it
// enters the hub only if that band is relayed); otherwise it is laid as a
// band would be: on the canvas's gutters, port to port (never on a label
// edge), going round the bands' ground where it can. It depends only on
// the two hosts and the map, never on time.
func MoveTrail(r Result, container, to string, opt Options) (Trail, error) {
	ci := slices.IndexFunc(r.Containers, func(c ContainerShape) bool { return c.ID == container })
	if ci < 0 {
		return Trail{}, fmt.Errorf("maplayout: no container %q", container)
	}
	from := r.Containers[ci].Host
	if from == to {
		return Trail{}, fmt.Errorf("maplayout: %q is already on %q", container, to)
	}
	s := layFrom(r, opt.withDefaults())
	if s.byID[to] == nil {
		return Trail{}, fmt.Errorf("maplayout: no host %q", to)
	}
	t := Trail{Container: container, From: from, To: to}
	if bi := slices.IndexFunc(r.Bands, func(b Band) bool { return b.ID == pairID(from, to) }); bi >= 0 {
		b := r.Bands[bi]
		t.Band, t.Ports, t.Path = b.ID, b.Ports, slices.Clone(b.Path)
		if b.A != from {
			t.Ports = [2]Port{b.Ports[1], b.Ports[0]}
			slices.Reverse(t.Path)
		}
	} else {
		c := s.newCanvas()
		for _, b := range r.Bands {
			var vs []int
			for _, p := range b.Path {
				if v, ok := c.vertexAt(p); ok {
					vs = append(vs, v)
				}
			}
			c.take(vs, b.ID)
			if len(vs) > 0 {
				c.ports[vs[0]], c.ports[vs[len(vs)-1]] = true, true
			}
		}
		t.Ports, t.Path = s.layDirect(c, s.byID[from], s.byID[to], "move|"+from+">"+to)
	}
	t.Cells = s.rasterise(t.Path)
	for i := range t.Path {
		t.Path[i] = t.Path[i].round()
	}
	return t, nil
}

// rasterise lists the canvas cells a path crosses, in order, leaving out
// every cell whose centre lies in a territory or on its edge; neighbours
// in the list are neighbours on the grid.
func (s *lay) rasterise(path []Point) []Axial {
	var out []Axial
	free := func(a Axial) bool {
		p := CellCentre(a)
		for _, h := range s.hosts {
			if insideConvex(hexPoly(h.centre, h.rad+0.02), p, 0) {
				return false
			}
		}
		return true
	}
	add := func(a Axial) {
		if !free(a) || (len(out) > 0 && out[len(out)-1] == a) {
			return
		}
		if len(out) > 0 && hexDist(out[len(out)-1], a) > 1 {
			last := out[len(out)-1]
			n := hexDist(last, a)
			for k := 1; k < n; k++ {
				m := CellAt(lerp(CellCentre(last), CellCentre(a), float64(k)/float64(n)))
				if m != out[len(out)-1] && free(m) {
					out = append(out, m)
				}
			}
		}
		out = append(out, a)
	}
	for i := 0; i+1 < len(path); i++ {
		n := max(1, int(math.Ceil(dist(path[i], path[i+1])/(CellWidth/4))))
		for k := 0; k <= n; k++ {
			add(CellAt(lerp(path[i], path[i+1], float64(k)/float64(n))))
		}
	}
	return out
}

// layFrom rebuilds the obstacles of a laid-out map: territories, labels
// and the hub.
func layFrom(r Result, o Options) *lay {
	s := &lay{o: o, byID: map[string]*host{}, trunks: map[string]*trunk{}}
	for _, hs := range r.Hosts {
		h := &host{Host: Host{ID: hs.ID, Name: hs.Name, Kind: hs.Kind, Online: hs.Online}, cell: hs.Cell, rings: hs.Rings,
			inr: hs.Inradius, rad: hs.Radius}
		h.moveTo(hs.At, o)
		s.hosts = append(s.hosts, h)
		s.byID[h.ID] = h
	}
	if r.Hub != nil {
		s.hubAt, s.hubC = r.Hub.At, r.Hub.Centre
		s.hubPoly = silhouette(s.hubC, o.HubRadius, o.HubLift)
	}
	return s
}
