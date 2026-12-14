package controller

import (
	"context"
	"reflect"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/instance"
)

// fakeNodes knows node names only; plan never calls a node. Every node is
// known unless paired is set.
type fakeNodes struct {
	local  string
	paired []string
}

func (f fakeNodes) Local() Node                          { return &RemoteNode{name: f.local} }
func (f fakeNodes) Get(name string) Node                 { return &RemoteNode{name: name} }
func (f fakeNodes) Ensure(context.Context, string) error { return nil }
func (f fakeNodes) Info(name string) NodeStatus          { return NodeStatus{Name: name} }
func (f fakeNodes) Known(name string) bool {
	if f.paired == nil || name == f.local {
		return true
	}
	for _, p := range f.paired {
		if p == name {
			return true
		}
	}
	return false
}

func testProject(names ...string) *compose.Project {
	p := &compose.Project{Name: "demo", Services: map[string]*compose.Service{}}
	for _, n := range names {
		p.Services[n] = &compose.Service{Name: n}
	}
	return p
}

func TestPlan_BaseAndOverlay_ResolvesEveryName(t *testing.T) {
	t.Parallel()
	nodes := fakeNodes{local: "laptop"}
	base := New(Deps{Project: testProject("api", "db", "web"), Nodes: nodes, Remote: "devbox"})
	base.placement = map[string]string{"api": "devbox", "db": "pg", "web": "laptop"}

	overlay := New(Deps{Project: testProject("api", "db", "web"), Base: base, Nodes: nodes,
		Identity: instance.Identity{Project: "demo", Instance: "feat"}})
	overlay.placement = map[string]string{"api": "laptop", "db": "pg", "web": "laptop"}
	overlay.forks = map[string]bool{"api": true}

	tests := []struct {
		name     string
		c        *Controller
		wantUsed []string
		want     map[string]want
	}{
		{
			name:     "base: every node it runs on holds every name",
			c:        base,
			wantUsed: []string{"devbox", "laptop", "pg"},
			want: map[string]want{
				"devbox/api": {real: true}, "pg/api": {target: "devbox", proj: "demo"}, "laptop/api": {target: "devbox", proj: "demo"},
				"pg/db": {real: true}, "devbox/db": {target: "pg", proj: "demo"}, "laptop/db": {target: "pg", proj: "demo"},
				"laptop/web": {real: true}, "devbox/web": {target: "laptop", proj: "demo"}, "pg/web": {target: "laptop", proj: "demo"},
			},
		},
		{
			name:     "overlay: only its forks' nodes; unforked names go straight to the base's node",
			c:        overlay,
			wantUsed: []string{"laptop"},
			want: map[string]want{
				"laptop/api": {real: true},
				"laptop/db":  {target: "pg", proj: "demo"},
				"laptop/web": {target: "laptop", proj: "demo"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := tt.c.plan()
			if got := sortedKeys(p.used); !reflect.DeepEqual(got, tt.wantUsed) {
				t.Errorf("used = %v, want %v", got, tt.wantUsed)
			}
			if !reflect.DeepEqual(p.slots, tt.want) {
				t.Errorf("slots = %+v\nwant    %+v", p.slots, tt.want)
			}
		})
	}
}

func TestPlan_BaseMoves_OverlayRetargets(t *testing.T) {
	t.Parallel()
	nodes := fakeNodes{local: "laptop"}
	base := New(Deps{Project: testProject("api", "db"), Nodes: nodes})
	base.placement = map[string]string{"api": "laptop", "db": "pg"}
	overlay := New(Deps{Project: testProject("api", "db"), Base: base, Nodes: nodes,
		Identity: instance.Identity{Project: "demo", Instance: "feat"}})
	overlay.placement = map[string]string{"api": "laptop", "db": "pg"}
	overlay.forks = map[string]bool{"api": true}

	before := overlay.plan().slots["laptop/db"]
	base.placement["db"] = "devbox"
	after := overlay.plan().slots["laptop/db"]
	if before.target != "pg" || after.target != "devbox" || before.key() == after.key() {
		t.Fatalf("db proxy: before %+v, after %+v", before, after)
	}
}
