package daemon

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/maplayout"
	"displacer.sh/displacer/internal/marks"
)

// The Map's data: a project's fleet turned into a maplayout.Input (hosts,
// the hub, containers, links, routes) and what the page draws beside the
// geometry (names, marks, states, worktrees). It's pure: mapCache lays it
// out and keeps each project's Placement between layouts.

// mapMain is the base's worktree key: main's colour, main's lines.
const mapMain = "main"

// thisMacName is how the map names this computer.
const thisMacName = "This Mac"

// hubID is the hub's ID on the map.
const hubID = "hub"

// mapInputs is what buildMap reads.
type mapInputs struct {
	in       Info
	base     controller.Status
	overlays []controller.Status // the base's worktrees, up or not
	rates    map[[2]string]Rate
	extra    MapExtra
	hostOf   func(machine string, local bool) string // a machine's host mark key
	now      time.Time                               // when it is read: staleness counts from it
}

// wtHues are the worktrees' colours, in order; past them a worktree is grey.
var wtHues = []string{"wt2", "wt3", "wt4", "wt1", "wt5", "wt6"}

// containerID is a container's ID on the map: the base's by service, a
// worktree's own copy by service and worktree.
func containerID(svc, wt string) string {
	if wt == mapMain {
		return svc
	}
	return svc + "@" + wt
}

// mapBuild is buildMap's work in progress: the layout's input, the page's
// side, and the machines the project's containers stand on.
type mapBuild struct {
	src  mapInputs
	in   maplayout.Input
	d    MapDecor
	used map[string]bool
}

// buildMap is the layout's Input and the page's side of it. Every machine
// stands on the map, the ones the project doesn't use yet empty, so there
// is somewhere to move a container to. The hub stands on the map whenever
// this Mac has one: on the machine it runs on when the project uses that
// machine, else on its own.
func buildMap(src mapInputs) (maplayout.Input, MapDecor) {
	b := &mapBuild{src: src, used: map[string]bool{src.in.Node: true}, d: MapDecor{ID: src.base.ID, Project: src.base.Project,
		Hosts: map[string]MapHost{}, Containers: map[string]MapContainer{}, Lines: map[string][][2]string{}}}
	d := &b.d
	machines := mapMachines(src)
	for _, svc := range src.base.Services {
		b.add(svc, src.base.ID, mapMain, cmp.Or(src.base.Branch, "main"), src.base.Databases, src.base.State == controller.StateUp)
	}
	agents := agentsByInstance(src.in.CodingAgents)
	main := MapWorktree{Key: mapMain, Instance: src.base.ID, Branch: cmp.Or(src.base.Branch, "main"), Hue: "wt-main", Main: true}
	d.Lines[mapMain] = baseLines(src, *d)
	main.Uses, main.Own = baseUses(*d), len(src.base.Services)
	main.Live, main.Problem = wtState(*d, main.Uses, nil, mapMain)
	d.Worktrees = append(d.Worktrees, main)
	n := 0
	for _, ov := range src.overlays {
		if ov.State != controller.StateUp {
			d.Idle++
			continue
		}
		hue := "wt-off"
		if n < len(wtHues) {
			hue = wtHues[n]
		}
		n++
		row := b.worktree(ov, hue, agents[ov.ID])
		if row.Stale, row.StaleReason = staleOf(ov, row, src.now); row.Stale {
			d.Stale++
		}
		d.Worktrees = append(d.Worktrees, row)
	}
	shown := map[string]bool{}
	for _, name := range machines.order {
		h := machines.byName[name]
		b.in.Hosts = append(b.in.Hosts, maplayout.Host{ID: name, Name: h.Name, Kind: machines.kind[name], Online: !h.Down})
		d.Hosts[name] = h
		shown[name] = true
	}
	d.Worktrees[0].Marks = mainMarks(*d, src)
	b.in.Links = mapLinks(src, machines, shown)
	if machines.hub != nil {
		b.in.Hub = &maplayout.Hub{ID: hubID}
		if b.used[machines.hubOn] {
			b.in.Hub.On = machines.hubOn
			machines.hub.On = machines.hubOn
		}
		d.Hub = machines.hub
	}
	d.Alone = len(machines.order) == 1
	d.Home = mapHome(src)
	b.in.Routes = allRoutes(d.Lines)
	return b.in, b.d
}

// add puts a service of instance inst on the map, in worktree wt, with
// the database branch keeps on it. A missing container stands where it is
// going when it is on its way somewhere (moving, starting), and where it
// belongs, down, when its instance is up: attention counts it as down
// there, and its card is how to start or move it again. Otherwise (the
// instance isn't up) it is left out.
func (b *mapBuild) add(svc controller.ServiceStatus, inst, wt, branch string, dbs []controller.DatabaseStatus, up bool) {
	if svc.Placement == "" || (svc.State == "missing" && svc.Busy == "" && !up) {
		return
	}
	id := containerID(svc.Service, wt)
	b.used[svc.Placement] = true
	b.in.Containers = append(b.in.Containers, maplayout.Container{ID: id, Host: svc.Placement, Worktree: wt, Service: svc.Service})
	c := mapContainerOf(svc, id, inst, wt)
	if db := mapDBOf(svc.Service, dbs); db != nil {
		db.Branch = branch
		c.DBs = append(c.DBs, *db)
	}
	b.d.Containers[id] = c
}

// worktree puts a running overlay's own copies on the map, and its
// databases on main's servers it doesn't fork, and returns its row of the
// worktree column.
func (b *mapBuild) worktree(ov controller.Status, hue string, agents []MapAgent) MapWorktree {
	d := &b.d
	wt := ov.Instance
	row := MapWorktree{Key: wt, Instance: ov.ID, Branch: cmp.Or(ov.Branch, wt), Hue: hue, Dir: ov.Dir}
	if sg := ov.Suggestions; sg != nil {
		row.Sync = len(sg.Fork) + len(sg.Redeploy)
	}
	forked := map[string]bool{}
	for _, svc := range ov.Services {
		if svc.Forked {
			forked[svc.Service] = true
			b.add(svc, ov.ID, wt, row.Branch, ov.Databases, ov.State == controller.StateUp)
		}
	}
	for _, db := range ov.Databases {
		if c, ok := d.Containers[containerID(db.Service, mapMain)]; ok && !forked[db.Service] && db.Name != "" {
			x := mapDBOf(db.Service, []controller.DatabaseStatus{db})
			x.Branch = row.Branch
			c.DBs = append(c.DBs, *x)
			d.Containers[c.ID] = c
		}
	}
	row.Uses, row.Own, row.Borrowed = overlayUses(b.src.base, forked, wt, *d)
	d.Lines[wt] = overlayLines(b.src, ov, forked, wt, *d)
	if len(agents) > 0 {
		row.Agent = &agents[0]
	}
	row.Live, row.Problem = wtState(*d, row.Uses, agents, wt)
	return row
}

// mapContainerOf is a service as the map shows it.
func mapContainerOf(svc controller.ServiceStatus, id, inst, wt string) MapContainer {
	c := MapContainer{ID: id, Service: svc.Service, Instance: inst, WT: wt, Host: svc.Placement, Image: svc.Image,
		State: svc.State, Status: svc.Status, OK: svc.Up() || svc.State == "missing" && svc.Busy != "", Busy: svc.Busy, Mark: marks.Service(svc)}
	if len(svc.Ports) > 0 {
		c.Port = fmt.Sprintf(":%d", svc.Ports[0])
	}
	c.URL = svc.URL
	for _, hp := range svc.HostPorts {
		c.Addrs = append(c.Addrs, MapAddr{Addr: hp.Addr(), Port: hp.Container})
	}
	switch {
	case svc.Team != "":
		c.Fixed = "team " + svc.Team + "'s base"
	case svc.Shared != "":
		c.Fixed = "team " + svc.Shared + "'s shared server"
	case svc.NetworkOf != "":
		c.Fixed = "shares " + svc.NetworkOf + "'s network"
	case svc.BindMounts:
		// the controller refuses to move it (validate), so the map doesn't offer to
		c.Fixed = "tied to this machine by its mounts"
	}
	return c
}

// mapDBOf is the database an instance keeps on its service svc, if svc
// is one of its database servers.
func mapDBOf(svc string, dbs []controller.DatabaseStatus) *MapDB {
	for _, db := range dbs {
		if db.Service == svc && db.Name != "" {
			return &MapDB{Name: db.Name, Engine: db.Engine, Mode: db.Mode, State: db.State, Base: db.Base, Team: db.Team}
		}
	}
	return nil
}

// mainMarks are the host marks of the machines main runs on.
func mainMarks(d MapDecor, src mapInputs) []string {
	on := map[string]bool{}
	for _, c := range d.Containers {
		if c.WT == mapMain {
			on[c.Host] = true
		}
	}
	var out []string
	for _, m := range sortedHosts(d.Hosts, src.in.Node) {
		if on[m] {
			out = append(out, d.Hosts[m].Mark)
		}
	}
	return out
}

// sortedHosts is the map's machines, this Mac first, then by name.
func sortedHosts(hosts map[string]MapHost, local string) []string {
	out := make([]string, 0, len(hosts))
	for k := range hosts {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i] == local) != (out[j] == local) {
			return out[i] == local
		}
		return out[i] < out[j]
	})
	return out
}

// wtState is a worktree's live work (an agent at work, a container busy)
// and its problem, if one of its own isn't running.
func wtState(d MapDecor, uses []string, agents []MapAgent, wt string) (bool, string) {
	live := len(agents) > 0
	problem := ""
	for _, id := range uses {
		c := d.Containers[id]
		if c.Busy != "" {
			live = true
		}
		if c.WT == wt && !c.OK && problem == "" {
			problem = c.Service + " " + cmp.Or(c.State, "down")
		}
	}
	return live, problem
}

// baseUses is every container of the base's.
func baseUses(d MapDecor) []string {
	var out []string
	for id, c := range d.Containers {
		if c.WT == mapMain {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// overlayUses is what a worktree runs on: its own copies and the base's
// it didn't copy, including a service only the worktree has, and how many
// of each.
func overlayUses(base controller.Status, forked map[string]bool, wt string, d MapDecor) (uses []string, own, borrowed int) {
	for _, svc := range base.Services {
		id := containerID(svc.Service, mapMain)
		if forked[svc.Service] {
			id = containerID(svc.Service, wt)
		}
		if _, ok := d.Containers[id]; !ok {
			continue
		}
		uses = append(uses, id)
		if forked[svc.Service] {
			own++
		} else {
			borrowed++
		}
	}
	for s := range forked {
		if !slices.ContainsFunc(base.Services, func(b controller.ServiceStatus) bool { return b.Service == s }) {
			uses = append(uses, containerID(s, wt))
			own++
		}
	}
	slices.Sort(uses)
	return uses, own, borrowed
}

// agentsByInstance is each instance's coding agents, as the map names them.
func agentsByInstance(as []CodingAgent) map[string][]MapAgent {
	out := map[string][]MapAgent{}
	for _, a := range as {
		if a.Instance == "" {
			continue
		}
		m := MapAgent{Name: cmp.Or(a.Title, a.Client)}
		if slug, name, ok := marks.Agent(a.Client, a.Title); ok {
			m.Slug, m.Name = slug, name
		}
		out[a.Instance] = append(out[a.Instance], m)
	}
	return out
}
