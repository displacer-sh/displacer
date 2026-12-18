package controller

import (
	"context"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

// portsNode is a recNode whose service containers report the ports in
// ports, as a node that reads images' EXPOSE does, and that keeps the
// proxies it was asked for.
type portsNode struct {
	*recNode
	ports   map[string][]int // service -> what its container reports
	running map[string]bool
	proxies map[string]wire.ProxySpec // service -> its latest proxy
}

func (n *portsNode) RunService(ctx context.Context, s wire.ServiceSpec) error {
	n.running[s.Service] = true
	return n.recNode.RunService(ctx, s)
}

func (n *portsNode) RemoveService(ctx context.Context, r wire.Ref) error {
	delete(n.running, r.Service)
	return n.recNode.RemoveService(ctx, r)
}

func (n *portsNode) RunProxy(ctx context.Context, p wire.ProxySpec) error {
	n.proxies[p.Service] = p
	return n.recNode.RunProxy(ctx, p)
}

func (n *portsNode) Status(context.Context, string) ([]wire.ContainerState, error) {
	var out []wire.ContainerState
	for svc := range n.running {
		out = append(out, wire.ContainerState{Service: svc, Role: "service", State: "running", Ports: n.ports[svc]})
	}
	return out, nil
}

type portsNodes struct{ m map[string]*portsNode }

func (f portsNodes) Local() Node                          { return f.m["laptop"] }
func (f portsNodes) Get(name string) Node                 { return f.m[name] }
func (f portsNodes) Ensure(context.Context, string) error { return nil }
func (f portsNodes) Info(name string) NodeStatus          { return NodeStatus{Name: name, Connected: true} }
func (f portsNodes) Known(name string) bool               { return f.m[name] != nil }

// portsSetup is api and db (postgres, no ports in the compose file) on the
// laptop, and box unused. Both nodes report db on 5432, its image's.
func portsSetup(t *testing.T) (*Controller, map[string]*portsNode) {
	t.Helper()
	log := &callLog{}
	mk := func(name string) *portsNode {
		return &portsNode{recNode: &recNode{name: name, log: log}, ports: map[string][]int{"db": {5432}},
			running: map[string]bool{}, proxies: map[string]wire.ProxySpec{}}
	}
	nodes := map[string]*portsNode{"laptop": mk("laptop"), "box": mk("box")}
	nodes["laptop"].running = map[string]bool{"api": true, "db": true}
	p := testProject("api", "db")
	p.Dir = t.TempDir()
	p.Services["db"].Image = "postgres:16-alpine"
	c := New(Deps{Project: p, Nodes: portsNodes{nodes}})
	c.placement = map[string]string{"db": "laptop", "api": "laptop"}
	c.running = map[string]bool{"laptop/db": true, "laptop/api": true}
	c.used = map[string]bool{"laptop": true}
	return c, nodes
}

func TestPlace_ImageExposedPorts_StandInListensOnThem(t *testing.T) {
	t.Parallel()
	c, nodes := portsSetup(t)
	ctx := context.Background()
	if _, err := c.Place(ctx, "db", "box"); err != nil {
		t.Fatal(err)
	}
	if got := nodes["laptop"].proxies["db"]; got.Target != "box" || !slices.Equal(got.Ports, []int{5432}) {
		t.Errorf("laptop's proxy for db %+v, want to box on [5432]", got)
	}
	if got := nodes["box"].proxies["api"]; got.Target != "laptop" || len(got.Ports) != 0 {
		t.Errorf("box's proxy for api %+v, want to laptop on none", got)
	}

	if _, err := c.Place(ctx, "db", "laptop"); err != nil {
		t.Fatal(err)
	}
	if !nodes["laptop"].running["db"] || nodes["box"].running["db"] {
		t.Errorf("db running on laptop %v, box %v; want laptop only", nodes["laptop"].running["db"], nodes["box"].running["db"])
	}
	if _, err := c.Place(ctx, "db", "box"); err != nil {
		t.Fatal(err)
	}
	if got := nodes["laptop"].proxies["db"]; !slices.Equal(got.Ports, []int{5432}) {
		t.Errorf("laptop's proxy for db after moving back and again %+v, want [5432]", got)
	}
}

func TestSurveyAtUp_RunningService_ProxiesUseItsPorts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		reported []int
		want     []int
	}{
		{"image's port", []int{5432}, []int{5432}},
		{"node from before image ports", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, nodes := portsSetup(t)
			c.placement["db"] = "box"
			nodes["laptop"].running = map[string]bool{"api": true, "db": true} // a stale db, reporting 9999
			nodes["laptop"].ports = map[string][]int{"db": {9999}}
			nodes["box"].running = map[string]bool{"db": true}
			nodes["box"].ports = map[string][]int{"db": tt.reported}
			c.adopting = true
			p := c.plan()
			if err := c.surveyAtUp(context.Background(), p); err != nil {
				t.Fatal(err)
			}
			if got := c.proxySpec("db", p.slots["laptop/db"]).Ports; !slices.Equal(got, tt.want) {
				t.Errorf("proxy ports %v, want %v", got, tt.want)
			}
			if len(c.survey) != 2 {
				t.Errorf("survey has %d nodes, want 2 for adopt", len(c.survey))
			}
		})
	}
}

func TestImagePortsNote_NodeVersion_WarnsOnlyWhenUnreachable(t *testing.T) {
	t.Parallel()
	old := NodeVersion{Version: wire.Version{Build: "0.3.3", Features: []string{wire.FeatAliases}}}
	cur := NodeVersion{Version: wire.This()}
	tests := []struct {
		name, svc, node string
		v               NodeVersion
		warn            bool
	}{
		{"old node, no ports", "db", "box", old, true},
		{"new node", "db", "box", cur, false},
		{"this machine", "db", "laptop", old, false},
		{"declares ports", "web", "box", old, false},
	}
	c, _ := portsSetup(t)
	c.proj.Services["web"] = testProject("web").Services["web"]
	c.proj.Services["web"].Ports = []int{80}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			note := c.imagePortsNote(tt.svc, tt.node, tt.v)
			if (note != "") != tt.warn {
				t.Errorf("note %q, want a warning: %v", note, tt.warn)
			}
			if tt.warn && !strings.Contains(note, "expose:") {
				t.Errorf("note %q doesn't name expose:", note)
			}
		})
	}
}
