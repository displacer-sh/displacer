package demo

import (
	"context"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/instance"
)

// The lone scenarios are a Map shaped like one a real daemon reports, with
// nothing the demo makes up: no latency, team machines or dependencies
// beyond the services' own. Project studio has seven services on a MacBook
// whose node name is its hostname, and one of them is restarting. Two
// servers are linked, edge-fra over p2p and build-box directly, and
// nothing runs on build-box. Lone has everything on This Mac, and
// LoneMoved has postgres moved to edge-fra.
const (
	Lone      = "lone"       // studio's seven services on This Mac, server-state restarting; edge-fra and build-box idle
	LoneMoved = "lone-moved" // the same with postgres on edge-fra
)

// loneNode is the MacBook's node name: its hostname, not "laptop".
const loneNode = "riley-macbook-air"

// loneServer is the server postgres moves to in LoneMoved.
const loneServer = "edge-fra"

// loneServices are studio's services as its status lists them.
var loneServices = []controller.ServiceStatus{
	{Service: "dashboard", Image: "studio-dashboard:local", Build: true, From: []string{"node:22-alpine"}, State: "running", Status: "Up 2 minutes"},
	{Service: "developers", Image: "studio-developers:local", Build: true, From: []string{"node:22-alpine"}, Ports: []int{8000},
		State: "running", Status: "Up 2 minutes"},
	{Service: "garage", Image: "studio-garage:dev", Build: true, From: []string{"dxflrs/garage:v2.1.0"}, Ports: []int{3900},
		State: "running", Status: "Up 2 minutes (healthy)"},
	{Service: "postgres", Image: "postgres:17-alpine", Ports: []int{5432}, State: "running", Status: "Up About a minute (healthy)"},
	{Service: "server", Image: "studio-server:local", Build: true, From: []string{"golang:1.24-alpine"}, Ports: []int{8000},
		State: "running", Status: "Up 2 minutes", DependsOn: []string{"postgres", "server-state"}},
	{Service: "server-state", Image: "busybox:1.37", State: "restarting", Status: "Restarting (0) 15 seconds ago"},
	{Service: "web", Image: "studio-web:local", Build: true, From: []string{"node:22-alpine"}, Ports: []int{8000},
		State: "running", Status: "Up 2 minutes"},
}

// loneWorld is one person's daemon with project studio: alone's pages with
// studio's status in place of shop's.
type loneWorld struct {
	*alone
}

// newLone builds a lone scenario, Lone or LoneMoved.
func newLone(scenario string) *loneWorld {
	a := newAlone(scenario, false)
	d := a.Daemon
	d.info = daemon.Info{Node: loneNode, PID: 4242, Agents: []daemon.AgentInfo{
		{Name: "build-box", Addr: "10.0.0.7:7443", Connected: true, Path: "direct"},
		{Name: loneServer, Addr: "203.0.113.10:7443", Connected: true, Path: "p2p"},
		{Name: "hub (hub)", Addr: "203.0.113.10:7600", Connected: true, Path: "direct"},
	}}
	nodes := []controller.NodeStatus{{Name: loneNode, Local: true, Connected: true},
		{Name: "build-box", Connected: true, Path: "direct"}, {Name: loneServer, Connected: true, Path: "p2p"}}
	var svcs []controller.ServiceStatus
	for _, s := range loneServices {
		s.Placement, s.Proxy = loneNode, "running"
		s.URL, s.HostPorts = loneAddrs(s.Service)
		if scenario == LoneMoved && s.Service == "postgres" {
			s.Placement = loneServer
		}
		s.Node = s.Placement
		svcs = append(svcs, s)
	}
	dir := "/Users/riley/src/studio"
	d.info.Projects = []daemon.ProjectInfo{{Name: "studio", Project: "studio", Instance: instance.BaseName, Dir: dir,
		File: dir + "/compose.yaml", State: controller.StateUp}}
	d.statuses["studio"] = controller.Status{Project: "studio", Instance: instance.BaseName, ID: "studio", State: controller.StateUp,
		Dir: dir, LocalNode: loneNode, Nodes: nodes, Services: svcs}
	return &loneWorld{alone: a}
}

// HostOf names each machine's vendor for its mark.
func (o *loneWorld) HostOf(name string) string {
	switch name {
	case loneNode:
		return "apple"
	case loneServer:
		return "linux"
	case "build-box":
		return "hetzner"
	}
	return ""
}

// MapExtra is empty: a real daemon gives nothing more.
func (o *loneWorld) MapExtra(string) daemon.MapExtra { return daemon.MapExtra{} }

// Pinned is empty: nothing is pinned.
func (o *loneWorld) Pinned() []string { return nil }

// WebMachines are the two servers.
func (o *loneWorld) WebMachines() ([]daemon.MachineView, error) {
	return []daemon.MachineView{
		{MachineInfo: device.MachineInfo{Name: "build-box", Addr: "10.0.0.7:7443"}, Connected: true, Path: "direct"},
		{MachineInfo: device.MachineInfo{Name: loneServer, Addr: "203.0.113.10:7443"}, Connected: true, Path: "p2p"},
	}, nil
}

// Stats is a round of samples for the MacBook and both servers.
func (o *loneWorld) Stats() daemon.Stats {
	st := daemon.Stats{Seq: 1, Every: 5 * time.Second}
	n := map[string]int{}
	for _, s := range o.statuses["studio"].Services {
		n[s.Placement]++
	}
	for _, m := range []machine{{loneNode, "apple", "local", 8, 16, 2.1, 9.8}, {"build-box", "hetzner", "direct", 8, 32, .4, 3.1},
		{loneServer, "linux", "p2p", 2, 4, .3, 1.9}} {
		st.Machines = append(st.Machines, daemon.MachineSeries{Name: m.name, Samples: o.history(m, n[m.name])})
	}
	return st
}

// RecentEvents is the whole of History.
func (o *loneWorld) RecentEvents(string) []controller.Event { return o.History() }

// History is studio coming up, and in LoneMoved postgres's move.
func (o *loneWorld) History() []controller.Event {
	ev := []controller.Event{
		{Time: o.started.Add(-3 * time.Minute), Project: "studio", Message: "studio is up on [" + loneNode + "]", State: controller.StateUp},
	}
	if o.scenario == LoneMoved {
		ev = append(ev, controller.Event{Time: o.started.Add(-time.Minute), Project: "studio", Message: "postgres moved to " + loneServer})
	}
	return ev
}

// ProjectUsage is studio's share of the MacBook.
func (o *loneWorld) ProjectUsage(name string) (cores, gb float64, ok bool) {
	if name == "studio" {
		return 1.2, 2.8, true
	}
	return 0, 0, false
}

// Calls24h is empty: no coding agent has called.
func (o *loneWorld) Calls24h(string) []int { return nil }

// TeamDetail is a team of one with both servers.
func (o *loneWorld) TeamDetail(context.Context) daemon.TeamDetail {
	s := device.Summary{Team: "riley", Name: "riley", Person: "p-riley", Identity: "riley@example.com", Role: "admin", Admin: true,
		Device: "dx_0a1b2c3d4e5f", People: 1, Machines: []string{"build-box", loneServer}}
	return daemon.TeamDetail{Summary: s, InTeam: true, Personal: true, Control: "this Mac"}
}

// loneAddrs is where the MacBook reaches a service: the host router's
// name for an HTTP one, and its published loopback ports.
func loneAddrs(svc string) (string, []controller.HostPort) {
	hp := func(c, h int) controller.HostPort { return controller.HostPort{Container: c, IP: "127.0.0.1", Host: h} }
	ports := map[string][]controller.HostPort{
		"developers": {hp(8000, 4322)},
		"garage":     {hp(3900, 9000), hp(3902, 9001)},
		"postgres":   {hp(5432, 5432)},
		"server":     {hp(8080, 8080), hp(8443, 8443), hp(8000, 8000)},
		"web":        {hp(8000, 4321)},
	}
	url := ""
	switch svc {
	case "developers", "garage", "server", "web":
		url = "http://" + svc + ".studio.localhost:7480"
	}
	return url, ports[svc]
}
