package controller

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/changes"
	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

func TestPlan_NetworkMode_StandInsWhereItHasAName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name             string
		mode             string
		onBox, onLaptop  want
		laptopHasSlot    bool
		advice, mayForks bool
	}{
		{"host: a stand-in beside it and on every other node", compose.NetworkHost,
			want{real: true, standIn: true, target: "box", proj: "demo"}, want{target: "box", proj: "demo"}, true, false, false},
		{"none: no name to stand in for", compose.NetworkNone,
			want{real: true}, want{}, false, true, true},
		{"project network: a proxy elsewhere", "",
			want{real: true}, want{target: "box", proj: "demo"}, true, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := testProject("app", "mon")
			p.Services["mon"].NetworkMode = tt.mode
			c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop"}, Remote: "box"})
			c.placement = map[string]string{"app": "laptop", "mon": "box"}
			pl := c.plan()
			if got := pl.slots[slot("box", "mon")]; got != tt.onBox {
				t.Errorf("box slot %+v, want %+v", got, tt.onBox)
			}
			got, ok := pl.slots[slot("laptop", "mon")]
			if ok != tt.laptopHasSlot || got != tt.onLaptop {
				t.Errorf("laptop slot %+v (%v), want %+v (%v)", got, ok, tt.onLaptop, tt.laptopHasSlot)
			}
			if c.mayMove("mon") != tt.advice {
				t.Errorf("advice may move mon: %v, want %v", c.mayMove("mon"), tt.advice)
			}
			if sug := c.suggest(changes.Report{Inputs: map[string][]string{"mon": {"compose.yaml"}}}); (sug.Fork["mon"] != "") != tt.mayForks {
				t.Errorf("sync suggests forking mon: %q, want %v", sug.Fork["mon"], tt.mayForks)
			}
			if spec := SpecFor(c.proj, "demo", "mon"); spec.NetworkMode != tt.mode {
				t.Errorf("spec NetworkMode %q, want %q", spec.NetworkMode, tt.mode)
			}
		})
	}
}

// portNode is a recNode whose machine already uses some ports.
type portNode struct {
	*recNode
	taken []int
}

func (n portNode) HostPorts(_ context.Context, p wire.HostPortsParams) (wire.HostPorts, error) {
	var out wire.HostPorts
	for _, port := range p.Ports {
		for _, t := range n.taken {
			if port == t {
				out.Taken = append(out.Taken, port)
			}
		}
	}
	return out, n.do("hostports")
}

type portNodes struct{ m map[string]Node }

func (f portNodes) Local() Node                          { return f.m["laptop"] }
func (f portNodes) Get(name string) Node                 { return f.m[name] }
func (f portNodes) Ensure(context.Context, string) error { return nil }
func (f portNodes) Info(name string) NodeStatus          { return NodeStatus{Name: name, Connected: true} }
func (f portNodes) Known(name string) bool               { return f.m[name] != nil }

// hostSetup is mon, with network_mode: host on port 18099, up on the
// laptop, and box, where taken ports are in use.
func hostSetup(t *testing.T, taken ...int) (*Controller, *callLog) {
	t.Helper()
	log := &callLog{}
	nodes := map[string]Node{
		"laptop": portNode{recNode: &recNode{name: "laptop", log: log, engine: "e1",
			made: map[string]bool{"app/service": true, "mon/service": true, "mon/proxy": true}}},
		"box": portNode{recNode: &recNode{name: "box", log: log, engine: "e2"}, taken: taken},
	}
	p := testProject("app", "mon")
	p.Dir = t.TempDir()
	p.Services["mon"].Image = "busybox"
	p.Services["mon"].Ports = []int{18099}
	p.Services["mon"].NetworkMode = compose.NetworkHost
	c := New(Deps{Project: p, Nodes: portNodes{nodes}})
	c.leftoverWait = 50 * time.Millisecond
	c.placement = map[string]string{"app": "laptop", "mon": "laptop"}
	c.running = map[string]bool{"laptop/app": true, "laptop/mon": true}
	c.applied = map[string]string{"laptop/mon": "laptop|demo|18099"}
	c.used = map[string]bool{"laptop": true}
	return c, log
}

func TestPlace_HostNetwork_MovesWithAPauseAndSaysWhatChanges(t *testing.T) {
	t.Parallel()
	c, log := hostSetup(t)
	res, err := c.Place(context.Background(), "mon", "box")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"box:hostports",                      // its ports are free there
		"box:warm busybox",                   // before the pause
		"laptop:proxy mon->laptop hold=true", // its own stand-in holds before it stops
		"box:proxy app->laptop hold=false",   // the target's names
		"box:proxy mon->box hold=true",       // its own, beside it, holding
		"laptop:stop mon",                    // pause: the old copy goes first
		"laptop:proxy mon->box hold=true",    // the slot it leaves holds too
		"box:status",                         // nothing was removed by hand
		"laptop:status",
		"box:run mon",                   // pause ends when it's ready
		"box:status",                    // the ports it's reached on
		"box:proxy mon->box hold=true",  // after the start, still holding
		"box:proxy mon->box hold=false", // release
		"laptop:proxy mon->box hold=false",
	}
	if !reflect.DeepEqual(log.calls, want) {
		t.Errorf("calls:\n got %q\nwant %q", log.calls, want)
	}
	notes := strings.Join(res.Notes, "\n")
	if c.placementOf("mon") != "box" || !strings.Contains(notes, "now listens on box's interfaces") {
		t.Errorf("placement %s, notes %q", c.placementOf("mon"), notes)
	}
}

func TestPlace_HostNetwork_PortTakenOnTarget_RefusedBeforeStopping(t *testing.T) {
	t.Parallel()
	c, log := hostSetup(t, 18099)
	_, err := c.Place(context.Background(), "mon", "box")
	if err == nil || !strings.Contains(err.Error(), "something on box already listens on port 18099") {
		t.Fatalf("err %v", err)
	}
	if !reflect.DeepEqual(log.calls, []string{"box:hostports"}) || c.placementOf("mon") != "laptop" {
		t.Errorf("calls %q, placement %s", log.calls, c.placementOf("mon"))
	}
}
