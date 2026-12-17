package maplayout

import "math"

// lay is one Layout call's working state.
type lay struct {
	o        Options
	hosts    []*host // in map order
	byID     map[string]*host
	hubPoly  []Point // the hub's silhouette, or nil
	hubAt    Axial   // where the hub stands
	hubC     Point
	trunks   map[string]*trunk
	occupied map[string][]Axial // each host's occupied slots, for its gutters' crowding
	laid     [][]Point          // the bands laid so far, straightened
	portsAt  map[string][]Point // each host's band ports so far
	problems []string
}

// Layout lays out the map. It is a pure function of its arguments.
func Layout(in Input, opt Options) Result {
	o := opt.withDefaults()
	in, problems := normalize(in)
	in.Previous = relaid(in.Previous, in)
	s := &lay{o: o, byID: map[string]*host{}, trunks: map[string]*trunk{}, portsAt: map[string][]Point{}, problems: problems}

	slot := assignSlots(in.Containers, in.Previous)
	held := map[string]bool{}
	for _, c := range in.Containers {
		held[c.Host] = true
	}
	for _, h := range in.Hosts {
		hh := newHost(h, hostRings(in.Containers, slot, h.ID, in.Previous), o)
		s.hosts = append(s.hosts, hh)
		s.byID[h.ID] = hh
	}
	var hub *host
	if in.Hub != nil {
		hub = newHubHost(hubKey, o)
		hub.cell = -1
	}
	af := newAffinity(in)
	star := isStar(in, af)
	order := assignCells(s.hosts, in.Previous, af, star)
	plan := hubPlan{star: star}
	if hub != nil && !star {
		placeHosts(order, nil, hubPlan{}, in.Previous, o) // where the peers would stand with no hub
		plan = hubPlan{targets: hubTargets(order, af), after: hubAfter(order, af), ties: af.ties()}
	}
	placeHosts(order, hub, plan, in.Previous, o)
	if hub != nil {
		s.hubAt, s.hubC, s.hubPoly = hub.at, hub.centre, hub.poly
	}

	res := Result{
		Units:     Units{TileRadius: o.TileRadius, TileLift: o.TileLift, HubRadius: o.HubRadius, HubLift: o.HubLift, BandWidth: o.BandWidth},
		Placement: Placement{Hosts: map[string]HostPlace{}, Slots: map[string]SlotRef{}, Relayed: relayedOf(in)},
	}
	cs := map[string]*ContainerShape{}
	for _, c := range in.Containers {
		h := s.byID[c.Host]
		at := h.at.Add(spiral(slot[c.ID] + 1)[slot[c.ID]])
		res.Containers = append(res.Containers, ContainerShape{ID: c.ID, Host: c.Host, Worktree: c.Worktree,
			Service: c.Service, Slot: slot[c.ID], At: at, Centre: at.Point()})
		res.Placement.Slots[c.ID] = SlotRef{Host: c.Host, Index: slot[c.ID]}
	}
	for i := range res.Containers {
		cs[res.Containers[i].ID] = &res.Containers[i]
	}
	for _, h := range s.hosts {
		res.Hosts = append(res.Hosts, s.hostShape(h, in.Containers, slot))
		res.Placement.Hosts[h.ID] = HostPlace{Cell: h.cell, At: h.at, Rings: h.rings}
	}
	if hub != nil {
		res.Placement.Hub = &HostPlace{Cell: hub.cell, At: hub.at}
	}

	bands, entries, dropped := s.layBands(in.Links, in.Hub)
	res.Bands, res.Dropped = bands, dropped
	if in.Hub != nil {
		res.Hub = &HubShape{ID: in.Hub.ID, On: in.Hub.On, At: s.hubAt, Centre: s.hubC, Radius: o.HubRadius, Entries: entries}
		if h, ok := s.byID[in.Hub.On]; ok {
			t := nearestOnPoly(h.poly, s.hubC)
			res.Hub.Tie = []Point{s.hubC.Add(t.Sub(s.hubC).Unit().Scale(o.HubRadius * 0.9)), t}
		}
	}
	byBand := map[string]*Band{}
	for i := range res.Bands {
		byBand[res.Bands[i].ID] = &res.Bands[i]
	}
	res.Routes = s.layRoutes(in.Routes, cs, byBand)
	if o.Roads {
		s.addRoads(&res)
	}
	res.Problems = s.problems
	res.Bounds = bounds(&res, s)
	roundResult(&res)
	return res
}

// hostShape is a placed host as the Result gives it, with its slots and
// the containers in them.
func (s *lay) hostShape(h *host, cs []Container, slot map[string]int) HostShape {
	hs := HostShape{ID: h.ID, Name: h.Name, Kind: h.Kind, Online: h.Online, Cell: h.cell, At: h.at,
		Centre: h.centre, Rings: h.rings, Fill: fillOrder(h.rings), Inradius: h.inr, Radius: h.rad, Polygon: h.poly,
		LabelEdge: labelEdge, Label: h.poly[labelEdge], LabelBox: [2]Point{h.label[0], h.label[2]}, LabelFar: [2]Point{h.far[0], h.far[2]}}
	who := map[int]string{}
	for _, c := range cs {
		if c.Host == h.ID {
			who[slot[c.ID]] = c.ID
		}
	}
	for i, a := range spiral(slotCount(h.rings)) {
		at := h.at.Add(a)
		hs.Slots = append(hs.Slots, Slot{Index: i, At: at, Centre: at.Point(), Container: who[i]})
	}
	return hs
}

// bounds is the box that holds everything drawn.
func bounds(r *Result, s *lay) Rect {
	b := Rect{Min: Point{math.Inf(1), math.Inf(1)}, Max: Point{math.Inf(-1), math.Inf(-1)}}
	add := func(ps ...Point) {
		for _, p := range ps {
			b.Min = Point{math.Min(b.Min[0], p[0]), math.Min(b.Min[1], p[1])}
			b.Max = Point{math.Max(b.Max[0], p[0]), math.Max(b.Max[1], p[1])}
		}
	}
	for _, h := range s.hosts {
		add(h.poly...)
		add(h.label...)
	}
	add(s.hubPoly...)
	for _, bd := range r.Bands {
		add(bd.Path...)
		add(bd.ChipBox[0], bd.ChipBox[1])
	}
	if math.IsInf(b.Min[0], 1) {
		return Rect{}
	}
	return b
}

// roundResult rounds every coordinate to 1e-4 so the JSON is the same
// whatever floating-point path produced it.
func roundResult(r *Result) {
	rp := func(ps []Point) {
		for i := range ps {
			ps[i] = ps[i].round()
		}
	}
	r.Bounds.Min, r.Bounds.Max = r.Bounds.Min.round(), r.Bounds.Max.round()
	if r.Hub != nil {
		rp(r.Hub.Tie)
		r.Hub.Centre = r.Hub.Centre.round()
		for i := range r.Hub.Entries {
			e := &r.Hub.Entries[i]
			e.At, e.Normal = e.At.round(), e.Normal.round()
		}
	}
	for i := range r.Hosts {
		h := &r.Hosts[i]
		h.Centre, h.Label = h.Centre.round(), h.Label.round()
		h.Inradius, h.Radius = round4(h.Inradius), round4(h.Radius)
		h.LabelBox = [2]Point{h.LabelBox[0].round(), h.LabelBox[1].round()}
		h.LabelFar = [2]Point{h.LabelFar[0].round(), h.LabelFar[1].round()}
		h.Polygon = append([]Point(nil), h.Polygon...)
		rp(h.Polygon)
		for j := range h.Slots {
			h.Slots[j].Centre = h.Slots[j].Centre.round()
		}
	}
	for i := range r.Containers {
		r.Containers[i].Centre = r.Containers[i].Centre.round()
	}
	for i := range r.Bands {
		b := &r.Bands[i]
		rp(b.Path)
		b.Chip = b.Chip.round()
		b.ChipBox = [2]Point{b.ChipBox[0].round(), b.ChipBox[1].round()}
		for j := range b.Ports {
			b.Ports[j].At, b.Ports[j].Normal = b.Ports[j].At.round(), b.Ports[j].Normal.round()
		}
	}
	for i := range r.Routes {
		rp(r.Routes[i].Path)
		rp(r.Routes[i].Rest)
		r.Routes[i].Offset = round4(r.Routes[i].Offset)
	}
}
