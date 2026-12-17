package maplayout

import (
	"cmp"
	"fmt"
	"math"
	"slices"
)

// layBands turns links into bands: hub entries, then each band's run on
// the canvas from port to port (or port to hub entry, twice), pulled
// straight, then chips. Relayed bands go first (their legs all converge
// on the hub, so they are the most hemmed in), then direct, then p2p,
// each kind by pair: a later band goes round ground an earlier one holds.
// A host has one leg to the hub, whatever number of relayed bands it is
// an end of: it reaches the hub by one connection, so every relayed band
// of that host runs on the same leg.
func (s *lay) layBands(links []Link, hub *Hub) ([]Band, []HubEntry, []string) {
	keep, dropped, problems := effectiveLinks(links)
	s.problems = append(s.problems, problems...)
	via := func(l Link) bool { return l.Kind == LinkRelayed && hub != nil }

	var legs []hubLeg
	uses := map[string]int{} // relayed bands per host
	for _, l := range keep {
		if !via(l) {
			continue
		}
		id := pairID(l.A, l.B)
		for _, h := range []string{l.A, l.B} {
			if uses[h]++; uses[h] == 1 {
				legs = append(legs, hubLeg{id, h, angleOf(s.byID[h].centre.Sub(s.hubC))})
			}
		}
	}
	entries := planHub(legs, s.hubC, 1/math.Sqrt(3))
	entryOf := map[string]HubEntry{}
	for _, e := range entries {
		entryOf[e.Host] = e
	}

	c := s.newCanvas()
	order := make([]int, len(keep))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int {
		return cmp.Or(boolCmp(via(keep[j]), via(keep[i])), cmp.Compare(linkRank(keep[i].Kind), linkRank(keep[j].Kind)))
	})
	type leg struct {
		port Port
		run  []Point // port to the hub's centre
	}
	legOf := map[string]leg{}
	bands := make([]Band, len(keep))
	chipOn := make([][]Point, len(keep))
	for _, i := range order {
		l := keep[i]
		id := pairID(l.A, l.B)
		b := Band{ID: id, A: l.A, B: l.B, Kind: l.Kind, LatencyMS: l.LatencyMS, ViaHub: via(l)}
		if b.ViaHub {
			var halves [2][]Point
			for k, hid := range []string{l.A, l.B} {
				lg, ok := legOf[hid]
				if !ok {
					e := entryOf[hid]
					lg.port, lg.run = s.layLeg(c, s.byID[hid], map[int]float64{c.entry[e.Corner]: 0}, id+"#"+hid)
					legOf[hid] = lg
				}
				b.Ports[k], halves[k] = lg.port, lg.run
			}
			b.Path = slices.Clone(halves[0])
			for k := len(halves[1]) - 2; k >= 0; k-- {
				b.Path = append(b.Path, halves[1][k])
			}
			chipOn[i] = b.Path
			switch {
			case uses[l.A] > 1 && uses[l.B] == 1:
				chipOn[i] = halves[1]
			case uses[l.B] > 1 && uses[l.A] == 1:
				chipOn[i] = halves[0]
			}
		} else {
			b.Ports, b.Path = s.layDirect(c, s.byID[l.A], s.byID[l.B], id)
			chipOn[i] = b.Path
		}
		bands[i] = b
	}
	var chips [][]Point
	for _, i := range order {
		bands[i].Chip = s.chipAt(chipOn[i], chips)
		box := s.chipBox(bands[i].Chip)
		bands[i].ChipBox = [2]Point{box[0], box[2]}
		chips = append(chips, box)
	}
	slices.SortFunc(entries, func(a, b HubEntry) int { return cmp.Or(cmp.Compare(a.Band, b.Band), cmp.Compare(a.Host, b.Host)) })
	return bands, entries, dropped
}

// layLeg runs from one of h's free ports to the cheapest of dst (a hub
// entry), on into the hub's centre, pulled straight; takes the ground; and
// returns the port and the run: the port's crossing, then the turns out
// to the hub's centre. If no run reaches dst, it may end at any entry: a
// host standing close beside the hub can leave its own entry's only
// gutter out within BandClear of its territory, and then its leg goes
// round to the next.
func (s *lay) layLeg(c *canvas, h *host, dst map[int]float64, seed string) (Port, []Point) {
	ends, ports := s.portEnds(c, h)
	vs := s.run(c, ends, dst, seed)
	if len(vs) == 0 {
		vs = s.run(c, ends, s.anyEntry(c, dst), seed)
	}
	if len(vs) == 0 {
		s.problems = append(s.problems, fmt.Sprintf("band %s: no clear run", seed))
		k := bestEdge(h, s.hubC)
		return Port{Host: h.ID, Edge: k, At: edgeMid(h, k), Normal: edgeNormal(k)}, []Point{edgeMid(h, k), s.hubC}
	}
	p := ports[vs[0]]
	c.ports[p.out], c.ports[p.in] = true, true
	run := []Point{p.at}
	for _, v := range vs {
		run = append(run, c.point(v))
	}
	port := portOf(h, p)
	run = s.squarePorts(s.straighten(append(run, s.hubC), h, nil, s.laid), h, nil, &port, nil)
	c.takeLine(run, seed)
	s.laid = append(s.laid, run)
	return port, run
}

// anyEntry is every hub entry as a Dijkstra end, those in dst first: the
// others cost a little more for each step round the hub from the nearest
// of dst, so a leg goes no further round than it must.
func (s *lay) anyEntry(c *canvas, dst map[int]float64) map[int]float64 {
	out := map[int]float64{}
	for k, v := range c.entry {
		steps := 6
		for w := range dst {
			if j, ok := c.isEnt[w]; ok {
				d := (k - j + 6) % 6
				steps = min(steps, d, 6-d)
			}
		}
		out[v] = float64(steps) * 0.5
	}
	return out
}

// layDirect runs a direct or p2p band from one of a's free ports to one
// of b's, pulled straight.
func (s *lay) layDirect(c *canvas, a, b *host, id string) ([2]Port, []Point) {
	ends, ports := s.portEnds(c, a)
	dst, dports := s.portEnds(c, b)
	vs := s.run(c, ends, dst, id)
	if len(vs) == 0 {
		s.problems = append(s.problems, fmt.Sprintf("band %s: no clear run", id))
		ka, kb := bestEdge(a, b.centre), bestEdge(b, a.centre)
		pa := Port{Host: a.ID, Edge: ka, At: edgeMid(a, ka), Normal: edgeNormal(ka)}
		pb := Port{Host: b.ID, Edge: kb, At: edgeMid(b, kb), Normal: edgeNormal(kb)}
		return [2]Port{pa, pb}, []Point{pa.At, pb.At}
	}
	pa, pb := ports[vs[0]], dports[vs[len(vs)-1]]
	for _, v := range []int{pa.out, pa.in, pb.out, pb.in} {
		c.ports[v] = true
	}
	path := []Point{pa.at}
	for _, v := range vs {
		path = append(path, c.point(v))
	}
	pts := [2]Port{portOf(a, pa), portOf(b, pb)}
	path = s.squarePorts(s.straighten(append(path, pb.at), a, b, s.laid), a, b, &pts[0], &pts[1])
	c.takeLine(path, id)
	s.laid = append(s.laid, path)
	return pts, path
}

// bestEdge is h's edge, the label edge aside, facing t most.
func bestEdge(h *host, t Point) int {
	d := t.Sub(h.centre).Unit()
	best, bk := math.Inf(-1), 0
	for k := range 6 {
		if k != labelEdge && edgeNormal(k).Dot(d) > best {
			best, bk = edgeNormal(k).Dot(d), k
		}
	}
	return bk
}

// offsetPath is a polyline moved sideways by o (to the left of its
// direction of travel), mitred, the mitre held to twice the offset.
func offsetPath(p []Point, o float64) []Point {
	out := make([]Point, len(p))
	norm := func(i int) Point { return p[i+1].Sub(p[i]).Perp().Unit() }
	for i := range p {
		var n1, n2 Point
		if i > 0 {
			n1 = norm(i - 1)
		}
		if i+1 < len(p) {
			n2 = norm(i)
		}
		if n1 == (Point{}) {
			n1 = n2
		}
		if n2 == (Point{}) {
			n2 = n1
		}
		n := n1.Add(n2).Unit()
		k := n.Dot(n1)
		if k < 0.5 {
			k = 0.5
		}
		out[i] = p[i].Add(n.Scale(o / k))
	}
	return out
}
