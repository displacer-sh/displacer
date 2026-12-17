package demo

import (
	"context"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/wire"
)

// Hubbed is a person who joined a hub and added two machines they reach
// through it: a droplet (do) and a Kubernetes cluster (doks), both still
// empty. Project mailroom's six services run on This Mac. Like the lone
// worlds it is shaped like a real daemon's report, with nothing made up.
const Hubbed = "hubbed" // mailroom's six services on This Mac; do and doks empty, both relayed by the hub

// hubbedNode is the MacBook's node name.
const hubbedNode = "riley-macbook-pro"

// hubbedServices are mailroom's services as its status lists them.
var hubbedServices = []controller.ServiceStatus{
	{Service: "postgres", Image: "postgres:17-alpine", Ports: []int{5432}, State: "running", Status: "Up 5 minutes (healthy)"},
	{Service: "api", Image: "mailroom-api:local", Build: true, From: []string{"golang:1.24-alpine"}, Ports: []int{8080},
		State: "running", Status: "Up 5 minutes", DependsOn: []string{"postgres", "mailpit"}},
	{Service: "web", Image: "mailroom-web:local", Build: true, From: []string{"node:22-alpine"}, Ports: []int{3000},
		State: "running", Status: "Up 5 minutes", DependsOn: []string{"api"}},
	{Service: "admin", Image: "mailroom-admin:local", Build: true, From: []string{"node:22-alpine"}, Ports: []int{3001},
		State: "running", Status: "Up 5 minutes", DependsOn: []string{"api"}},
	{Service: "mailpit", Image: "axllent/mailpit:v1.21", Ports: []int{1025, 8025}, State: "running", Status: "Up 5 minutes (healthy)"},
	{Service: "worker", Image: "mailroom-api:local", Build: true, From: []string{"golang:1.24-alpine"},
		State: "running", Status: "Up 5 minutes", DependsOn: []string{"postgres"}},
}

// hubbedWorld is one person's daemon with project mailroom and a hub.
type hubbedWorld struct {
	*alone
}

// newHubbed builds Hubbed.
func newHubbed() *hubbedWorld {
	a := newAlone(Hubbed, false)
	d := a.Daemon
	d.info = daemon.Info{Node: hubbedNode, PID: 4242, Agents: []daemon.AgentInfo{
		{Name: "do", Addr: "hub:do", Connected: true, Path: "relay", Platform: &wire.Platform{Engine: "docker", Provider: "digitalocean", VM: true}},
		{Name: "doks", Addr: "hub:doks", Connected: true, Path: "relay", Platform: &wire.Platform{Engine: "kubernetes", Provider: "digitalocean"}},
		{Name: "hub (hub)", Addr: "203.0.113.20:7443", Connected: true, Path: "direct"},
	}}
	nodes := []controller.NodeStatus{{Name: hubbedNode, Local: true, Connected: true},
		{Name: "do", Connected: true, Path: "relay"}, {Name: "doks", Connected: true, Path: "relay"}}
	var svcs []controller.ServiceStatus
	for _, s := range hubbedServices {
		s.Placement, s.Node, s.Proxy = hubbedNode, hubbedNode, "running"
		svcs = append(svcs, s)
	}
	dir := "/Users/riley/src/mailroom"
	d.info.Projects = []daemon.ProjectInfo{{Name: "mailroom", Project: "mailroom", Instance: instance.BaseName, Dir: dir,
		File: dir + "/compose.yaml", State: controller.StateUp}}
	d.statuses["mailroom"] = controller.Status{Project: "mailroom", Instance: instance.BaseName, ID: "mailroom", State: controller.StateUp,
		Dir: dir, LocalNode: hubbedNode, Nodes: nodes, Services: svcs}
	return &hubbedWorld{alone: a}
}

// HostOf names each machine's vendor for its mark.
func (o *hubbedWorld) HostOf(name string) string {
	if name == hubbedNode {
		return "apple"
	}
	return "digitalocean"
}

// MapExtra is empty: a real daemon gives nothing more.
func (o *hubbedWorld) MapExtra(string) daemon.MapExtra { return daemon.MapExtra{} }

// Pinned is mailroom.
func (o *hubbedWorld) Pinned() []string { return []string{"mailroom"} }

// WebMachines are the two machines.
func (o *hubbedWorld) WebMachines() ([]daemon.MachineView, error) {
	return []daemon.MachineView{
		{MachineInfo: device.MachineInfo{Name: "do", Addr: "hub:do"}, Connected: true, Path: "relay"},
		{MachineInfo: device.MachineInfo{Name: "doks", Addr: "hub:doks"}, Connected: true, Path: "relay"},
	}, nil
}

// Stats is a round of samples for the MacBook and both machines.
func (o *hubbedWorld) Stats() daemon.Stats {
	st := daemon.Stats{Seq: 1, Every: 5 * time.Second}
	for _, m := range []machine{{hubbedNode, "apple", "local", 10, 32, 2.4, 11.2}, {"do", "digitalocean", "relay", 4, 8, .1, 0.9},
		{"doks", "digitalocean", "relay", 4, 16, .2, 1.4}} {
		n := 0
		if m.name == hubbedNode {
			n = len(hubbedServices)
		}
		st.Machines = append(st.Machines, daemon.MachineSeries{Name: m.name, Samples: o.history(m, n)})
	}
	return st
}

// RecentEvents is the whole of History.
func (o *hubbedWorld) RecentEvents(string) []controller.Event { return o.History() }

// History is mailroom coming up.
func (o *hubbedWorld) History() []controller.Event {
	return []controller.Event{{Time: o.started.Add(-5 * time.Minute), Project: "mailroom",
		Message: "mailroom is up on [" + hubbedNode + "]", State: controller.StateUp}}
}

// ProjectUsage is mailroom's share of the MacBook.
func (o *hubbedWorld) ProjectUsage(name string) (cores, gb float64, ok bool) {
	if name == "mailroom" {
		return 1.4, 3.1, true
	}
	return 0, 0, false
}

// Calls24h is empty: no coding agent has called.
func (o *hubbedWorld) Calls24h(string) []int { return nil }

// TeamDetail is a team of one with both machines.
func (o *hubbedWorld) TeamDetail(context.Context) daemon.TeamDetail {
	s := device.Summary{Team: "riley", Name: "riley", Person: "p-riley", Identity: "riley@example.com", Role: "admin", Admin: true,
		Device: "dx_5e6f7a8b9c0d", People: 1, Machines: []string{"do", "doks"}}
	return daemon.TeamDetail{Summary: s, InTeam: true, Personal: true, Control: "this Mac"}
}
