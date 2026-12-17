package demo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/instance"
)

// The scenarios beside New's Default, Problem and HubDown: a person on
// this Mac with little or nothing else, for the first-run and sparse
// states of every view.
const (
	Solo       = "solo"        // This Mac only, a team of one: shop just brought up, no agent at work
	NoProject  = "noproject"   // a fresh install with nothing added
	Empty      = "empty"       // NoProject's other name (Machines' empty state)
	Two        = "two"         // a team of one with This Mac and the devbox: shop split over them
	TeamServer = "team-server" // This Mac only, in team acme: its shared servers and the hub
)

// Scenarios are every scenario Open knows, in the order help lists them.
var Scenarios = []string{Default, Problem, HubDown, Solo, Two, TeamServer, NoProject, Empty, Lone, LoneMoved, Hubbed}

// Open builds the demo world for any scenario in [Scenarios]. The empty
// scenario is [Default].
func Open(scenario string) (World, error) {
	switch scenario {
	case "", Default, Problem, HubDown:
		return New(scenario)
	case Solo, Two, TeamServer:
		return newAlone(scenario, true), nil
	case NoProject, Empty:
		return newAlone(scenario, false), nil
	case Lone, LoneMoved:
		return newLone(scenario), nil
	case Hubbed:
		return newHubbed(), nil
	}
	return nil, fmt.Errorf("unknown demo scenario %q: %s", scenario, strings.Join(Scenarios, ", "))
}

// alone is the demo world of one person on this Mac, perhaps with the
// devbox or a team's servers: its own Info and statuses in the embedded
// Daemon, and the sources that differ.
type alone struct {
	*Daemon
	project bool // shop is added
	devbox  bool // the devbox is this person's too (Two)
	team    bool // in team acme, with its hub and shared servers (TeamServer)
}

// soloServices are shop's nine; onDevbox are those Two runs on the devbox.
var (
	soloServices = []string{"web", "api", "db", "cache", "search", "worker", "queue", "mail", "pdf"}
	onDevbox     = map[string]bool{"db": true, "search": true, "worker": true}
)

// newAlone builds one of the alone scenarios, with shop if project is
// set.
func newAlone(scenario string, project bool) *alone {
	d := &Daemon{scenario: scenario, started: time.Now(), statuses: map[string]controller.Status{}}
	a := &alone{Daemon: d, project: project, devbox: scenario == Two, team: scenario == TeamServer}
	d.info = daemon.Info{Node: localNode, PID: 4242}
	nodes := []controller.NodeStatus{{Name: localNode, Local: true, Connected: true}}
	if a.devbox {
		d.info.Agents = append(d.info.Agents, daemon.AgentInfo{Name: "devbox", Addr: "devbox.local:7443", Connected: true, Path: "direct"})
		nodes = append(nodes, controller.NodeStatus{Name: "devbox", Connected: true, Path: "direct"})
	}
	if a.team {
		d.info.Agents = append(d.info.Agents, daemon.AgentInfo{Name: "hub (hub)", Addr: "hub.acme.dev:7600", Connected: true, Path: "direct"})
	}
	if project {
		a.addShop(nodes)
	}
	return a
}

// addShop adds shop: its base, on This Mac (and the devbox), and five
// worktrees, one of them up.
func (a *alone) addShop(nodes []controller.NodeStatus) {
	d := a.Daemon
	dir := "/Users/riley/src/shop"
	var base []controller.ServiceStatus
	for _, s := range soloServices {
		m := localNode
		if a.devbox && onDevbox[s] {
			m = "devbox"
		}
		base = append(base, d.service(s, m, false, ""))
	}
	d.info.Projects = append(d.info.Projects, daemon.ProjectInfo{Name: "shop", Project: "shop", Instance: instance.BaseName,
		Dir: dir, File: dir + "/compose.yaml", State: controller.StateUp})
	d.statuses["shop"] = controller.Status{Project: "shop", Instance: instance.BaseName, ID: "shop", State: controller.StateUp,
		Dir: dir, LocalNode: localNode, Nodes: nodes, Services: base}
	for i, b := range []string{"fix/cart-total", "feat/billing", "feat/invoices-pdf", "chore/deps-bump", "fix/login"} {
		id, state := "shop."+slug(b), controller.StateDown
		if i == 0 {
			state = controller.StateUp
		}
		d.info.Projects = append(d.info.Projects, daemon.ProjectInfo{Name: id, Project: "shop", Instance: slug(b), Branch: b,
			Dir: dir + "-" + slug(b), File: dir + "-" + slug(b) + "/compose.yaml", State: state})
		st := controller.Status{Project: "shop", Instance: slug(b), ID: id, Base: "shop", Branch: b, State: state,
			Dir: dir + "-" + slug(b), LocalNode: localNode, Nodes: nodes}
		if state == controller.StateUp {
			st.Services = d.overlayServices(base, nil, b)
		}
		d.statuses[id] = st
	}
}

// own are the machines this person has: This Mac, and the devbox in Two.
func (a *alone) own() []machine {
	if a.devbox {
		return machines[:2]
	}
	return machines[:1]
}

// Stats is This Mac's engine (8 cores, 12 GB) and the devbox's, lightly
// used.
func (a *alone) Stats() daemon.Stats {
	n := map[string]int{}
	if a.project {
		for _, s := range a.statuses["shop"].Services {
			n[s.Node]++
		}
	}
	st := daemon.Stats{Seq: 1, Every: 5 * time.Second}
	for _, m := range a.own() {
		if m.name == localNode {
			m.coresUsed, m.gbUsed = 1.9, 7.2
		} else {
			m.coresUsed, m.gbUsed = 1.1, 6.4
		}
		st.Machines = append(st.Machines, daemon.MachineSeries{Name: m.name, Samples: a.history(m, n[m.name])})
	}
	return st
}

// WebMachines is the devbox in Two, else none.
func (a *alone) WebMachines() ([]daemon.MachineView, error) {
	out := []daemon.MachineView{}
	if a.devbox {
		out = append(out, daemon.MachineView{MachineInfo: device.MachineInfo{Name: "devbox", Tags: tags["devbox"], Addr: "devbox.local:7443"},
			Connected: true, Path: "direct"})
	}
	return out, nil
}

// RecentEvents is the whole of History.
func (a *alone) RecentEvents(string) []controller.Event { return a.History() }

// History is shop just brought up, or nothing without shop.
func (a *alone) History() []controller.Event {
	if !a.project {
		return nil
	}
	where := "[laptop]"
	if a.devbox {
		where = "[laptop devbox]"
	}
	return []controller.Event{
		{Time: a.started.Add(-4 * time.Minute), Project: "shop", Message: "shop is starting"},
		{Time: a.started.Add(-3 * time.Minute), Project: "shop", Message: "shop is up on " + where, State: controller.StateUp},
		{Time: a.started.Add(-2 * time.Minute), Project: "shop.fix-cart-total", Message: "shop.fix-cart-total is up on [laptop]",
			State: controller.StateUp},
	}
}

// LastLooked is before shop was brought up.
func (a *alone) LastLooked() time.Time { return a.started.Add(-time.Hour) }

// WebTeam is team acme in TeamServer, else riley's team of one.
func (a *alone) WebTeam() daemon.WebTeam {
	if a.team {
		return a.Daemon.WebTeam()
	}
	return daemon.WebTeam{Name: "riley", Person: "riley@acme.dev", People: 1, Personal: true}
}

// TeamDetail is team acme without its machines in TeamServer, else
// riley's team of one, with the devbox in Two.
func (a *alone) TeamDetail(ctx context.Context) daemon.TeamDetail {
	if a.team {
		t := a.Daemon.TeamDetail(ctx)
		t.Summary.Machines = nil
		return t
	}
	s := device.Summary{Team: "riley", Name: "riley", Person: "p-riley", Identity: "riley@acme.dev", Role: "admin", Admin: true,
		Device: "dx_1a2b3c4d5e6f", People: 1}
	if a.devbox {
		s.Machines = []string{"devbox"}
	}
	return daemon.TeamDetail{Summary: s, InTeam: true, Personal: true, Control: "this Mac"}
}

// Pinned is shop, when there is a shop.
func (a *alone) Pinned() []string {
	if a.project {
		return []string{"shop"}
	}
	return nil
}

// ProjectUsage is shop's share of This Mac.
func (a *alone) ProjectUsage(name string) (cores, gb float64, ok bool) {
	if a.project && name == "shop" {
		return 1.6, 3.9, true
	}
	return 0, 0, false
}

// Calls24h has calls for shop this hour only, since it was just brought
// up.
func (a *alone) Calls24h(name string) []int {
	if !a.project || name != "shop" {
		return nil
	}
	out := make([]int, 24)
	out[23] = 14
	return out
}

// MapExtra is the default world's dependencies, and in Two a short
// round trip to the devbox, which is on the same network.
func (a *alone) MapExtra(string) daemon.MapExtra {
	x := daemon.MapExtra{DependsOn: mapDeps()}
	if a.devbox {
		x.Latency = map[[2]string]float64{{"laptop", "devbox"}: 3}
	}
	return x
}
