package maplayout

import "testing"

// loneInput is the map of the demo's lone scenarios, shaped like a real
// daemon's: seven containers on this Mac, or six there and one on the edge
// server, plus an idle server, with both servers linked to this Mac.
func loneInput(moved bool) Input {
	in := Input{
		Hosts: []Host{{ID: "mac", Name: "This Mac", Kind: KindThisMac, Online: true}, {ID: "edge", Name: "edge", Kind: KindServer, Online: true},
			{ID: "box", Name: "build-box", Kind: KindServer, Online: true}},
		Links:  []Link{{A: "mac", B: "edge", Kind: LinkP2P}, {A: "mac", B: "box", Kind: LinkDirect}},
		Routes: []Route{{From: "dashboard", To: "server"}, {From: "server", To: "postgres"}, {From: "server", To: "server-state"}},
	}
	for _, s := range []string{"dashboard", "developers", "garage", "postgres", "server", "server-state", "web"} {
		h := "mac"
		if moved && s == "postgres" {
			h = "edge"
		}
		in.Containers = append(in.Containers, Container{ID: s, Host: h, Worktree: "main", Service: s})
	}
	return in
}

func TestLayout_OneSlotHosts_BandsRunOnGutters(t *testing.T) {
	for _, moved := range []bool{false, true} {
		r := Layout(loneInput(moved), Options{})
		if len(r.Problems) > 0 {
			t.Errorf("moved %v: problems %v", moved, r.Problems)
		}
		hosts := hostByID(r)
		for _, b := range r.Bands {
			if len(b.Path) < 3 {
				t.Errorf("moved %v: band %s is a straight line %v", moved, b.ID, b.Path)
			}
			for _, p := range b.Ports {
				h := hosts[p.Host]
				if held(r, p.Host) == 0 {
					continue // an empty host is small: its bands leave by its corners
				}
				// a port sits on an edge, clear of its corners
				for _, c := range h.Polygon {
					if dist(p.At, c) < 0.1 {
						t.Errorf("moved %v: band %s leaves %s at its corner %v", moved, b.ID, p.Host, c)
					}
				}
			}
		}
		for _, rt := range r.Routes {
			if rt.Unrouted {
				t.Errorf("moved %v: route %s unrouted", moved, rt.ID)
			}
		}
	}
}

// TestLayout_EveryHost_HasAFreeSlot: a machine with one container gets a
// ring, not a slot it fills, and a full ring opens the next; only an empty
// one stays a single (free) slot.
func TestLayout_EveryHost_HasAFreeSlot(t *testing.T) {
	r := Layout(loneInput(true), Options{})
	for _, h := range r.Hosts {
		if held(r, h.ID) >= len(h.Slots) {
			t.Errorf("%s: %d containers in %d slots", h.ID, held(r, h.ID), len(h.Slots))
		}
	}
	h := hostByID(r)
	if h["edge"].Rings != 1 || h["box"].Rings != 0 || h["box"].Inradius != DefaultOptions().Margin {
		t.Errorf("edge rings %d; empty box rings %d inradius %v", h["edge"].Rings, h["box"].Rings, h["box"].Inradius)
	}
}

// held is how many containers stand on host.
func held(r Result, host string) int {
	n := 0
	for _, c := range r.Containers {
		if c.Host == host {
			n++
		}
	}
	return n
}
