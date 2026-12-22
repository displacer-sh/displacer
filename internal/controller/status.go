package controller

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"displacer.sh/displacer/internal/changes"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/wire"
)

// Status reports every service: where it runs, its container, and the
// proxies standing in for it on the instance's other nodes.
func (c *Controller) Status(ctx context.Context) Status {
	st := Status{Project: c.ident.Project, Instance: c.ident.Name(), ID: c.id, Branch: c.ident.Branch,
		Dir: c.proj.Dir, ComposeFile: c.proj.File, LocalNode: c.localName(), RemoteNode: c.remote,
		EnvFile: c.EnvFile(), State: StateUp}
	if c.defaults != nil {
		st.DefaultsFile = defaults.Path(c.proj.Dir)
	}
	urls := map[string]string{}
	for _, svc := range c.proj.SortedNames() {
		urls[svc] = c.URL(svc) // before c.mu is held: URL reads forks
	}
	if c.IsOverlay() {
		st.Base = c.base.id
	}
	if on, tb := c.TeamBase(); tb.Team != "" {
		st.TeamBase = fmt.Sprintf("team %s's base on %s (main @ %.7s)", tb.Team, on, tb.SHA)
		st.Team = &TeamBaseStatus{Team: tb.Team, Node: on, Repo: tb.Repo, Project: tb.Project, SHA: tb.SHA,
			Services: tb.Services, Updated: tb.Updated, Error: tb.Error}
		if tb.Error != "" {
			st.Errors = append(st.Errors, "team base: last update failed: "+tb.Error)
		}
	}
	st.OwnBase = c.ownBaseChosen()
	var rep changes.Report
	if c.IsOverlay() {
		r, err := c.detectRecent(ctx)
		if err != nil {
			st.Errors = append(st.Errors, "change detection: "+err.Error())
		} else {
			rep = r
			st.Git = gitStat(r.Stat)
			if sug := c.suggest(r); !sug.empty() {
				st.Suggestions = &sug
			}
		}
	}
	if c.IsOverlay() && rep.Inputs != nil {
		st.Advice = c.advise(ctx, &rep)
	} else {
		st.Advice = c.advise(ctx, nil)
	}
	if n := c.Needs(); len(n) > 0 {
		st.Needs = n
	}
	used := sortedKeys(c.usedNodes())
	byNode := map[string]map[string]wire.ContainerState{} // node -> "svc/role" -> state
	for _, n := range used {
		ns := c.nodes.Info(n)
		ns.Local = n == c.localName()
		st.Nodes = append(st.Nodes, ns)
		m := map[string]wire.ContainerState{}
		cs, err := c.nodeFor(n).Status(ctx, c.id)
		if err != nil {
			st.Errors = append(st.Errors, n+": "+err.Error())
		}
		for _, x := range cs {
			m[x.Service+"/"+x.Role] = x
			if x.Shared == "" && x.Service != "" && newerLabels(x) {
				st.Errors = append(st.Errors, newerNote(n, x))
			}
		}
		byNode[n] = m
	}
	notHere := map[string]bool{}
	for _, svc := range c.missingHere(ctx) {
		notHere[svc] = true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.phase != "" {
		st.State = c.phase
	}
	for _, svc := range c.proj.SortedNames() {
		s := c.proj.Services[svc]
		ss := ServiceStatus{Service: svc, Ports: s.Ports, Build: s.Build != nil, BindMounts: s.Tied() != "",
			From: c.baseImagesOf(s), Icon: s.Icon, NetworkOf: s.NetworkOf, NetworkMode: s.NetworkMode,
			Busy: c.busy[svc], Away: c.away[svc].From, NotHere: notHere[svc], DependsOn: s.DependsOn, Forked: c.IsOverlay() && c.forks[svc],
			Changed: rep.Reason(svc), Pinned: c.pinned[svc], URL: urls[svc], HostPorts: c.hostPortsOf(svc),
			Source: c.sourceState(svc, c.placement[svc])}
		if st.Suggestions != nil {
			if why, ok := st.Suggestions.Fork[svc]; ok {
				ss.Suggest = "fork: " + why
			} else if why, ok := st.Suggestions.Redeploy[svc]; ok {
				ss.Suggest = "redeploy: " + why
			}
		}
		if c.IsOverlay() && !ss.Forked {
			ss.Placement = c.base.placementOf(svc)
			ss.Node, ss.State, ss.Proxy = ss.Placement, "base", proxyState(byNode, used, "", svc)
			st.Services = append(st.Services, ss)
			continue
		}
		n := c.placement[svc]
		ss.Placement, ss.Node, ss.State = n, n, "missing"
		ss.Own = c.isOwnChoice(svc)
		if c.teamService(svc) {
			ss.Team = c.team.Info.Team
		}
		if o, ok := c.origin[svc]; ok {
			ss.Default, ss.DefaultFrom, ss.DefaultNode, ss.Placed = o.Placement, o.Source, o.node, n != o.node
		}
		if x, ok := byNode[n][svc+"/service"]; ok {
			ss.State, ss.Status, ss.Image, ss.Shared = x.State, x.Status, x.Image, x.Shared
			ss.Replicas, ss.Ready = x.Replicas, x.Ready
		}
		ss.Proxy = proxyState(byNode, used, n, svc)
		ss.Published = c.published(svc)
		ss.Busy = phaseBusy(c.phase, ss)
		st.Services = append(st.Services, ss)
	}
	st.Databases = c.databases()
	st.Events = append([]Event(nil), c.events...)
	return st
}

// phaseBusy is what a service of an instance that is starting or stopping
// is doing, so a container not there yet (or not any more) reads as
// intended rather than broken. A move already under way says so itself.
func phaseBusy(phase string, ss ServiceStatus) string {
	switch {
	case ss.Busy != "":
		return ss.Busy
	case phase == StateStopping:
		return StateStopping
	case phase == StateStarting && !ss.Up():
		return StateStarting
	}
	return ""
}

// proxyState summarizes svc's proxies on every used node but skip.
func proxyState(byNode map[string]map[string]wire.ContainerState, used []string, skip, svc string) string {
	var bad []string
	n := 0
	for _, node := range used {
		if node == skip {
			continue
		}
		n++
		if x, ok := byNode[node][svc+"/proxy"]; !ok {
			bad = append(bad, "missing on "+node)
		} else if x.State != "running" {
			bad = append(bad, x.State+" on "+node)
		}
	}
	switch {
	case n == 0:
		return "-"
	case len(bad) == 0:
		return "running"
	}
	sort.Strings(bad)
	return strings.Join(bad, ", ")
}

// published lists svc's host routes, marking a base's port that
// startRoutes couldn't bind. c.mu is held.
func (c *Controller) published(svc string) []string {
	var out []string
	for _, pm := range c.proj.Services[svc].Published {
		replica := ""
		if pm.Replica > 0 {
			replica = fmt.Sprintf(" (replica %d)", pm.Replica)
		}
		if c.IsOverlay() {
			if hp := c.hostPorts[routeKey(svc, pm)]; hp != 0 {
				out = append(out, fmt.Sprintf("127.0.0.1:%d->%d%s", hp, pm.Container, replica))
			}
			continue
		}
		host := pm.HostIP
		if host == "" || host == "0.0.0.0" {
			host = "127.0.0.1"
		}
		r := fmt.Sprintf("%s:%d->%d%s", host, pm.Host, pm.Container, replica)
		if _, ok := c.routes[routeKey(svc, pm)]; !ok && c.routesStarted {
			r += " (port taken: not routed)"
		}
		out = append(out, r)
	}
	return out
}

// Logs returns the last tail lines of svc's container wherever it runs.
// An overlay's unforked service is the base's, so its logs are too.
func (c *Controller) Logs(ctx context.Context, svc string, tail int) (string, error) {
	if c.proj.Services[svc] == nil {
		return "", fmt.Errorf("unknown service %q", svc)
	}
	if !c.forked(svc) {
		return c.base.Logs(ctx, svc, tail)
	}
	return c.nodeFor(c.placementOf(svc)).Logs(ctx, wire.Ref{Project: c.id, Service: svc, Tail: tail})
}
