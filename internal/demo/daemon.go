package demo

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/instance"
)

// The scenarios of the default world, for its healthy and failing states.
const (
	Default = "default" // everything up, five agents at work
	Problem = "problem" // hetzner-2 down: ledger's containers stopped
	HubDown = "hubdown" // the hub unreachable: hetzner-2, which it relays, with it
)

// errDemo is every action's answer: the demo changes nothing.
var errDemo = errors.New("the demo changes nothing")

// Daemon is the default demo world: a [World] and its optional sources,
// with team acme, five machines, twenty projects and five coding agents
// at work.
type Daemon struct {
	scenario string
	started  time.Time
	info     daemon.Info
	statuses map[string]controller.Status
}

var _ World = (*Daemon)(nil)

// New builds the world for a scenario (Default, Problem or HubDown);
// Open knows the rest.
func New(scenario string) (*Daemon, error) {
	if scenario == "" {
		scenario = Default
	}
	if scenario != Default && scenario != Problem && scenario != HubDown {
		return nil, fmt.Errorf("unknown demo scenario %q: default, problem or hubdown", scenario)
	}
	d := &Daemon{scenario: scenario, started: time.Now(), statuses: map[string]controller.Status{}}
	d.build()
	return d, nil
}

// down reports whether the scenario has a machine unreachable.
func (d *Daemon) down(machine string) bool {
	return (d.scenario == Problem || d.scenario == HubDown) && machine == "hetzner-2"
}

// build fills in the world: the agents with their versions and faults,
// the hub, every project and the coding agents.
func (d *Daemon) build() {
	d.info = daemon.Info{Node: localNode, PID: 4242}
	for _, m := range machines[1:] {
		a := daemon.AgentInfo{Name: m.name, Addr: m.name + ".acme.internal:7443", Connected: !d.down(m.name), Path: m.link}
		if m.link == "relay" {
			a.Via = "hub"
		}
		version(&a)
		release(&a)
		a.Platform = platforms[m.name]
		if d.down(m.name) {
			a.Path, a.Via, a.WasUp, a.DownSince = "", "", true, d.started.Add(-14*time.Minute)
			a.Why, a.Fix = "no answer on its address or through the hub", "check the server is on"
			if d.scenario == HubDown {
				a.Why, a.Fix = "relayed through the hub, which is unreachable", "check the hub's server is on"
			}
		}
		d.info.Agents = append(d.info.Agents, a)
	}
	hub := daemon.AgentInfo{Name: "hub (hub)", Addr: "hub.acme.dev:7600", Connected: true, Path: "direct"}
	hubVersion(&hub)
	if d.scenario == HubDown {
		hub = daemon.AgentInfo{Name: hub.Name, Addr: hub.Addr, WasUp: true, DownSince: d.started.Add(-6 * time.Minute),
			Why: "no answer from hub.acme.dev:7600", Fix: "check the hub's server is on"}
	}
	d.info.Agents = append(d.info.Agents, hub)
	for _, p := range projects {
		d.addProject(p)
	}
	for _, a := range agents {
		d.info.CodingAgents = append(d.info.CodingAgents, daemon.CodingAgent{ID: len(d.info.CodingAgents) + 1, Client: a.client,
			Dir: "/Users/riley/src/" + a.project + "-" + slug(a.branch), Since: d.started.Add(-time.Duration(a.minutes) * time.Minute),
			Instance: a.project + "." + slug(a.branch)})
	}
}

// slug is a branch's instance name.
func slug(branch string) string { return strings.ReplaceAll(branch, "/", "-") }

// addProject adds a project's base and its worktrees, and their statuses.
// The team runs atlas and shop from main on hetzner-1, and riley also runs
// their own base of shop. Worktree feat/billing has changed api since it
// last synced, so it suggests forking api.
func (d *Daemon) addProject(p project) {
	dir := "/Users/riley/src/" + p.name
	d.info.Projects = append(d.info.Projects, daemon.ProjectInfo{Name: p.name, Project: p.name, Instance: instance.BaseName,
		Dir: dir, File: dir + "/compose.yaml", State: controller.StateUp})
	var mine []fork
	for _, f := range forks {
		if f.project == p.name {
			mine = append(mine, f)
		}
	}
	base := d.baseServices(p, mine)
	st := controller.Status{Project: p.name, Instance: instance.BaseName, ID: p.name, State: controller.StateUp,
		Dir: dir, LocalNode: localNode, Nodes: d.nodes(), Services: base}
	if hasService(base, "db") {
		st.Databases = []controller.DatabaseStatus{{Service: "db", Engine: "postgres", Name: strings.ReplaceAll(p.name, "-", "_"), State: "base"}}
	}
	switch p.name {
	case "atlas":
		st.Team = &controller.TeamBaseStatus{Team: "acme", Node: "hetzner-1", Repo: "acme/atlas", Project: "atlas",
			SHA: "9f0e21b7c4d2a8e1", Updated: d.started.Add(-2 * time.Hour)}
	case "shop":
		st.Team = &controller.TeamBaseStatus{Team: "acme", Node: "hetzner-1", Repo: "acme/shop", Project: "shop",
			SHA: "a1b2c3d9e8f7a6b5", Updated: d.started.Add(-4 * time.Minute)}
		st.OwnBase = true
	}
	d.statuses[p.name] = st
	for i, b := range d.worktrees(p, mine) {
		id := p.name + "." + slug(b)
		state := controller.StateUp
		if i >= p.active {
			state = controller.StateDown
		}
		d.info.Projects = append(d.info.Projects, daemon.ProjectInfo{Name: id, Project: p.name, Instance: slug(b), Branch: b,
			Dir: dir + "-" + slug(b), File: dir + "-" + slug(b) + "/compose.yaml", State: state})
		ov := controller.Status{Project: p.name, Instance: slug(b), ID: id, Base: p.name, Branch: b, State: state,
			Dir: dir + "-" + slug(b), LocalNode: localNode, Nodes: d.nodes()}
		if state == controller.StateUp {
			ov.Services = d.overlayServices(base, mine, b)
			if b == "feat/billing" {
				ov.Suggestions = &controller.Suggestions{Fork: map[string]string{"api": "api/ changed"}}
			}
			ov.Git = d.gitStat(b)
			if hasService(base, "db") {
				name := strings.ReplaceAll(p.name, "-", "_")
				ov.Databases = []controller.DatabaseStatus{{Service: "db", Engine: "postgres", Mode: "copy", Name: name + "__" + strings.NewReplacer("/", "_", "-", "_").Replace(b),
					Base: name, State: "created"}}
			}
		}
		d.statuses[id] = ov
	}
}

// gitStat is how far a worktree has moved from main. chore/deps-bump was
// merged days ago and nobody has touched it since, so the Map calls it
// stale; the others have work of their own from this morning.
func (d *Daemon) gitStat(branch string) *controller.GitStat {
	if branch == "chore/deps-bump" {
		t := d.started.Add(-5 * 24 * time.Hour)
		return &controller.GitStat{LastCommit: t, Touched: t}
	}
	t := d.started.Add(-2 * time.Hour)
	return &controller.GitStat{Ahead: 2, Files: 3, Added: 48, Deleted: 11, LastCommit: t, Touched: t}
}

// baseServices spreads a project's base containers over its machines:
// its places less the machines its forks take.
func (d *Daemon) baseServices(p project, mine []fork) []controller.ServiceStatus {
	var out []controller.ServiceStatus
	k := 0
	for _, pl := range p.places {
		n := pl.n
		for _, f := range mine {
			if f.machine == pl.machine {
				n--
			}
		}
		for range n {
			name := services[k%len(services)]
			k++
			out = append(out, d.service(name, pl.machine, false, ""))
		}
	}
	return out
}

// service is one service's status on a machine: exited if the machine is
// down, else running.
func (d *Daemon) service(name, machine string, forked bool, busy string) controller.ServiceStatus {
	state := "running"
	if d.down(machine) {
		state = "exited"
	}
	return controller.ServiceStatus{Service: name, Placement: machine, Node: machine, State: state, Status: "Up 3 hours",
		Image: images[name], Proxy: "running", Forked: forked, Busy: busy}
}

// worktrees names a project's worktrees: those its forks and agents work
// in first (they are active), then from the pool.
func (d *Daemon) worktrees(p project, mine []fork) []string {
	var out []string
	add := func(b string) {
		if len(out) < p.total && !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	for _, a := range agents {
		if a.project == p.name {
			add(a.branch)
		}
	}
	for _, f := range mine {
		add(f.branch)
	}
	for _, b := range branches {
		add(b)
	}
	return out
}

// overlayServices is a worktree's services: its own copies, then the
// base's others marked as the base's.
func (d *Daemon) overlayServices(base []controller.ServiceStatus, mine []fork, branch string) []controller.ServiceStatus {
	var out []controller.ServiceStatus
	own := map[string]bool{}
	for _, f := range mine {
		if f.branch == branch {
			out = append(out, d.service(f.service, f.machine, true, f.busy))
			own[f.service] = true
		}
	}
	for _, s := range base {
		if !own[s.Service] {
			s.State, s.Forked = "base", false
			out = append(out, s)
		}
	}
	return out
}

// nodes are every machine as a project's status lists them.
func (d *Daemon) nodes() []controller.NodeStatus {
	out := []controller.NodeStatus{{Name: localNode, Local: true, Connected: true}}
	for _, m := range machines[1:] {
		out = append(out, controller.NodeStatus{Name: m.name, Connected: !d.down(m.name), Path: m.link})
	}
	return out
}

// hasService reports whether ss has a service called name.
func hasService(ss []controller.ServiceStatus, name string) bool {
	for _, s := range ss {
		if s.Service == name {
			return true
		}
	}
	return false
}
