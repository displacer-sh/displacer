package maplayout

import "testing"

func TestCellAt_SlotCentres_AreCellCentres(t *testing.T) {
	for _, a := range spiral(slotCount(4)) {
		want := Axial{4*a.Q - 4*a.R, 4*a.Q + 8*a.R}
		if got := CellAt(a.Point()); got != want {
			t.Errorf("slot %v: cell %v, want %v", a, got, want)
		}
		if dist(CellCentre(want), a.Point()) > 1e-9 {
			t.Errorf("slot %v: centres differ", a)
		}
	}
}

func TestMoveTrail_EveryMove_CellsOutsideTerritories(t *testing.T) {
	for _, sc := range []scenario{{"nowt", scenarioNowt()}, {"many", scenarioMany()}, {"two", scenarioTwo()}} {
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
					checkTrail(t, r, tr)
				}
			}
		})
	}
}

func checkTrail(t *testing.T, r Result, tr Trail) {
	t.Helper()
	if len(tr.Cells) == 0 {
		t.Fatalf("%s -> %s: no cells", tr.Container, tr.To)
	}
	for i, a := range tr.Cells {
		p := CellCentre(a)
		for _, h := range r.Hosts {
			if insideConvex(h.Polygon, p, 0) {
				t.Fatalf("%s -> %s: cell %v inside %s", tr.Container, tr.To, a, h.ID)
			}
		}
		if i > 0 && hexDist(tr.Cells[i-1], a) != 1 {
			t.Fatalf("%s -> %s: cells %v and %v are not neighbours", tr.Container, tr.To, tr.Cells[i-1], a)
		}
	}
	hs := hostByID(r)
	for i, p := range tr.Ports {
		if p.Edge == hs[p.Host].LabelEdge {
			t.Errorf("%s -> %s: port %d on the label edge", tr.Container, tr.To, i)
		}
	}
	if dist(CellCentre(tr.Cells[0]), tr.Ports[0].At) > 3*CellWidth ||
		dist(CellCentre(tr.Cells[len(tr.Cells)-1]), tr.Ports[1].At) > 3*CellWidth {
		t.Errorf("%s -> %s: trail does not run port to port", tr.Container, tr.To)
	}
}

func TestMoveTrail_BadMoves_Error(t *testing.T) {
	r := Layout(scenarioNowt(), Options{})
	tests := []struct{ name, c, to string }{{"no container", "nope", "nas"}, {"same host", "api.main", "nas"}, {"no host", "api.main", "zz"}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := MoveTrail(r, tt.c, tt.to, Options{}); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func TestMoveTrail_Repeated_Same(t *testing.T) {
	r := Layout(scenarioMany(), Options{})
	a, _ := MoveTrail(r, "web.main", "build", Options{})
	b, _ := MoveTrail(r, "web.main", "build", Options{})
	if mustJSON(t, Result{Hub: &HubShape{Tie: a.Path}}) != mustJSON(t, Result{Hub: &HubShape{Tie: b.Path}}) || len(a.Cells) != len(b.Cells) {
		t.Error("two calls differ")
	}
}
