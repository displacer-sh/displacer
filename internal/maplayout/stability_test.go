package maplayout

import "testing"

func slotsOf(r Result) map[string]SlotRef { return r.Placement.Slots }

func TestLayout_AddContainer_ExistingSlotsKept(t *testing.T) {
	tests := []struct {
		name     string
		add      Container
		previous bool
	}{
		{"sorts last, no Previous", c("zz", "main", "nas"), false},
		{"sorts first, with Previous", c("aa", "main", "nas"), true},
		{"grows a ring, with Previous", c("aa", "main", "edge"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := scenarioNowt()
			before := Layout(in, Options{})
			in.Containers = append(in.Containers, tt.add)
			if tt.previous {
				p := before.Placement
				in.Previous = &p
			}
			after := Layout(in, Options{})
			for id, s := range slotsOf(before) {
				if slotsOf(after)[id] != s {
					t.Errorf("%s moved: %v -> %v", id, s, slotsOf(after)[id])
				}
			}
			bc, ac := containerByID(before), containerByID(after)
			for id := range bc {
				if bc[id].At.Sub(hostAt(before, bc[id].Host)) != ac[id].At.Sub(hostAt(after, ac[id].Host)) {
					t.Errorf("%s moved within its host", id)
				}
			}
		})
	}
}

func hostAt(r Result, id string) Axial { return hostByID(r)[id].At }

func (a Axial) Sub(b Axial) Axial { return Axial{a.Q - b.Q, a.R - b.R} }

func TestLayout_RemoveThenAdd_WithPrevious_HoleReused(t *testing.T) {
	in := scenarioNowt()
	first := Layout(in, Options{})
	gone := "db.main"
	hole := first.Placement.Slots[gone]
	var kept []Container
	for _, x := range in.Containers {
		if x.ID != gone {
			kept = append(kept, x)
		}
	}
	in.Containers = kept
	in.Routes = keepRoutes(in).Routes
	p1 := first.Placement
	in.Previous = &p1
	second := Layout(in, Options{})
	for id, s := range second.Placement.Slots {
		if first.Placement.Slots[id] != s {
			t.Errorf("%s moved after a removal: %v -> %v", id, first.Placement.Slots[id], s)
		}
	}
	in.Containers = append(in.Containers, c("zz", "fb", "nas"))
	p2 := second.Placement
	in.Previous = &p2
	third := Layout(in, Options{})
	if got := third.Placement.Slots["zz.fb"]; got != hole {
		t.Errorf("new arrival took %v, want the hole %v", got, hole)
	}
}

func TestLayout_AddHost_ExistingHostsKept(t *testing.T) {
	tests := []struct {
		name     string
		add      Host
		previous bool
	}{
		{"sorts last, no Previous", Host{ID: "zz", Name: "zz", Kind: KindTeam, Online: true}, false},
		{"sorts first among servers, with Previous", Host{ID: "aa", Name: "aa", Kind: KindServer, Online: true}, true},
		{"big newcomer, with Previous", Host{ID: "ab", Name: "ab", Kind: KindServer, Online: true}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := scenarioMany()
			before := Layout(in, Options{})
			in.Hosts = append(in.Hosts, tt.add)
			if tt.add.ID == "ab" {
				for i := range 30 {
					in.Containers = append(in.Containers, c("x"+itoa(i), "big", "ab"))
				}
			}
			if tt.previous {
				p := before.Placement
				in.Previous = &p
			}
			after := Layout(in, Options{})
			ah := hostByID(after)
			for _, h := range before.Hosts {
				if ah[h.ID].Centre != h.Centre {
					t.Errorf("%s moved: %v -> %v", h.ID, h.Centre, ah[h.ID].Centre)
				}
			}
			if after.Hub.Centre != before.Hub.Centre {
				t.Errorf("the hub moved: %v -> %v", before.Hub.Centre, after.Hub.Centre)
			}
			if len(after.Problems) > 0 {
				t.Errorf("problems: %v", after.Problems)
			}
		})
	}
}

// TestLayout_RingGrowth_WholeRingsWithAFreeSlot: a territory grows by
// whole rings, starts at one even when empty, and always keeps a slot
// free, so a drag always has a place.
func TestLayout_RingGrowth_WholeRingsWithAFreeSlot(t *testing.T) {
	tests := []struct{ n, rings, slots int }{{0, 1, 7}, {1, 1, 7}, {6, 1, 7}, {7, 2, 19}, {18, 2, 19}, {19, 3, 37}, {100, 6, 127}}
	for _, tt := range tests {
		in := Input{Hosts: []Host{hMac}}
		for i := range tt.n {
			in.Containers = append(in.Containers, c("s"+itoa(i), "main", "mac"))
		}
		h := Layout(in, Options{}).Hosts[0]
		if h.Rings != tt.rings || len(h.Slots) != tt.slots {
			t.Errorf("%d containers: rings %d slots %d, want %d %d", tt.n, h.Rings, len(h.Slots), tt.rings, tt.slots)
		}
	}
}

func TestLayout_LeaveOuterRing_TerritoryKeptOnlyWithPrevious(t *testing.T) {
	in := Input{Hosts: []Host{hMac, hNas}}
	for i := range 7 { // the seventh fills ring 1, so ring 2 opens for a free slot
		in.Containers = append(in.Containers, c("s"+itoa(i), "main", "mac"))
	}
	base := Layout(in, Options{})
	in.Containers[6].Host = "nas"
	tests := []struct {
		name  string
		prev  *Placement
		rings int
	}{
		{"with Previous, kept", &base.Placement, 2},
		{"without, shrinks", nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := in
			in.Previous = tt.prev
			if got := hostByID(Layout(in, Options{}))["mac"].Rings; got != tt.rings {
				t.Errorf("mac rings %d, want %d", got, tt.rings)
			}
		})
	}
}
