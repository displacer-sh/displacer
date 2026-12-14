package daemon

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/instance"
)

// The Projects page's aggregate (GET /app/v1/projects): a row per project,
// its instances added up, and the fleet's totals. Health comes from
// Attention and LiveOf, so the page, the sidebar and the panel agree; CPU
// and memory are the services' own figures (wire.WorkloadStats) from each
// machine's latest sample, summed here so the page doesn't sum them.

// Project health, worst first.
const (
	HealthProblem = "problem" // Attention names one of its instances
	HealthLive    = "live"    // displacer is doing something to it now
	HealthUp      = "up"      // services of its own are running
	HealthIdle    = "idle"    // nothing of its own runs
)

// ProjectRow is one project: its base and worktrees together.
type ProjectRow struct {
	Name string `json:"name"`
	// ID is the instance its row opens: the base, else its first worktree.
	ID     string `json:"id"`
	Branch string `json:"branch,omitempty"` // the base's branch
	Health string `json:"health"`
	// Problem is Attention's short line for its first problem.
	Problem string `json:"problem,omitempty"`
	// Failed counts its services that are down when they shouldn't be (an
	// instance that failed outright counts one); Advice, the changes
	// displacer suggests to where its services run.
	Failed      int `json:"failed"`
	Advice      int `json:"advice"`
	Worktrees   int `json:"worktrees"`
	WorktreesUp int `json:"worktreesUp"`
	// Services are its own: a base's, and each worktree's own copies.
	Services   int              `json:"services"`
	ServicesUp int              `json:"servicesUp"`
	Machines   []ProjectMachine `json:"machines"`
	// CPU (CPUs busy) and MemUsed are its running services' together, from
	// the machines that report them; Measured says at least one did.
	CPU      float64 `json:"cpu"`
	MemUsed  uint64  `json:"memUsed"`
	Measured bool    `json:"measured"`
	// Last is when something last happened in it, as far as the daemon's
	// event history goes back, and LastWhat what it was.
	Last     time.Time `json:"last,omitzero"`
	LastWhat string    `json:"lastWhat,omitempty"`
}

// ProjectMachine is a machine a project's running services use.
type ProjectMachine struct {
	Name string `json:"name"`
	Host string `json:"host,omitempty"` // its vendor mark's key
}

// ProjectTotals are the rows added up; Machines counts each machine once.
type ProjectTotals struct {
	Projects    int     `json:"projects"`
	Services    int     `json:"services"`
	ServicesUp  int     `json:"servicesUp"`
	Worktrees   int     `json:"worktrees"`
	WorktreesUp int     `json:"worktreesUp"`
	Machines    int     `json:"machines"`
	CPU         float64 `json:"cpu"`
	MemUsed     uint64  `json:"memUsed"`
	Measured    bool    `json:"measured"`
	Failed      int     `json:"failed"`
	Advice      int     `json:"advice"`
}

// ProjectsView is /app/v1/projects's answer, rows in the daemon's order.
type ProjectsView struct {
	Projects []ProjectRow  `json:"projects"`
	Totals   ProjectTotals `json:"totals"`
	AsOf     time.Time     `json:"asOf,omitzero"`
}

// ProjectsInput is what ProjectsOf reads, all of it from Backend.
type ProjectsInput struct {
	Info     Info
	Statuses map[string]controller.Status
	Problems []Problem
	Live     Live
	Stats    Stats // each machine's latest sample is used
	Events   []controller.Event
	HostOf   func(machine string) string // "" when nothing says
}

// projectsRoutes serves GET /app/v1/projects.
func projectsRoutes(mux *http.ServeMux, b Backend) {
	get(mux, "/app/v1/projects", func(*http.Request) (any, error) {
		in, snap := b.Info(), b.Snapshot()
		statuses, stats := snap.Statuses(), b.Stats().Last(1)
		problems := Attention(in, statuses, stats)
		host := func(m string) string {
			if m == in.Node {
				return localHost()
			}
			return b.HostOf(m)
		}
		v := ProjectsOf(ProjectsInput{Info: in, Statuses: statuses, Problems: problems,
			Live: LiveOf(in, statuses, problems, snap.AsOf()), Stats: stats, Events: b.RecentEvents(""), HostOf: host})
		v.AsOf = snap.AsOf()
		return v, nil
	})
}

// ProjectsOf adds up each project's instances, in the order Info lists them.
func ProjectsOf(x ProjectsInput) ProjectsView {
	v := ProjectsView{Projects: []ProjectRow{}}
	rows := map[string]*ProjectRow{}
	var order []string
	used := map[string]map[string]bool{}
	for _, p := range x.Info.Projects {
		r := rows[p.Project]
		if r == nil {
			r = &ProjectRow{Name: p.Project, ID: p.Name, Machines: []ProjectMachine{}}
			rows[p.Project], used[p.Project] = r, map[string]bool{}
			order = append(order, p.Project)
		}
		addInstance(r, p, x.Statuses[p.Name], used[p.Project])
	}
	problems(rows, x.Problems)
	for _, w := range x.Live.Work {
		if r := rows[projectOfID(w.Instance)]; r != nil && r.Health != HealthProblem {
			r.Health = HealthLive
		}
	}
	usage(rows, x.Stats)
	lastEvents(rows, x.Events, x.Statuses)
	all := map[string]bool{}
	for _, name := range order {
		r := rows[name]
		r.Machines = machinesOf(used[name], x.Info.Node, x.HostOf)
		for m := range used[name] {
			all[m] = true
		}
		if r.Health == "" {
			r.Health = HealthIdle
			if r.ServicesUp > 0 {
				r.Health = HealthUp
			}
		}
		v.Projects = append(v.Projects, *r)
		t := &v.Totals
		t.Projects++
		t.Services, t.ServicesUp = t.Services+r.Services, t.ServicesUp+r.ServicesUp
		t.Worktrees, t.WorktreesUp = t.Worktrees+r.Worktrees, t.WorktreesUp+r.WorktreesUp
		t.CPU, t.MemUsed, t.Measured = t.CPU+r.CPU, t.MemUsed+r.MemUsed, t.Measured || r.Measured
		t.Failed, t.Advice = t.Failed+r.Failed, t.Advice+r.Advice
	}
	v.Totals.Machines = len(all)
	return v
}

// addInstance adds one instance's services, worktree and advice to its
// row, and the machines its running services use to used. A worktree's
// services that are the base's, reached through proxies, aren't its own.
func addInstance(r *ProjectRow, p ProjectInfo, st controller.Status, used map[string]bool) {
	overlay := p.Instance != instance.BaseName
	if overlay {
		r.Worktrees++
		if p.State == controller.StateUp {
			r.WorktreesUp++
		}
	} else {
		r.ID = p.Name
		r.Branch = cmp.Or(p.Branch, st.Branch)
	}
	r.Advice += len(st.Advice)
	for _, svc := range st.Services {
		if svc.State == "base" || (overlay && !svc.Forked) {
			continue
		}
		r.Services++
		if svc.Up() {
			r.ServicesUp++
			if svc.Placement != "" {
				used[svc.Placement] = true
			}
		}
	}
}

// problems marks the rows Attention names and counts what failed.
func problems(rows map[string]*ProjectRow, ps []Problem) {
	for _, p := range ps {
		r := rows[p.Subject]
		if p.Kind != ProblemInstance || r == nil {
			continue
		}
		if r.Health != HealthProblem {
			r.Health, r.Problem = HealthProblem, p.What
		}
		r.Failed += max(1, len(p.Down))
	}
}

// usage sums each machine's latest figures for its services by project.
func usage(rows map[string]*ProjectRow, stats Stats) {
	for _, m := range stats.Machines {
		if len(m.Samples) == 0 {
			continue
		}
		for _, w := range m.Samples[len(m.Samples)-1].Workloads {
			if r := rows[projectOfID(w.Project)]; r != nil {
				r.CPU += w.CPU
				r.MemUsed += w.MemUsed
				r.Measured = true
			}
		}
	}
}

// lastEvents sets each row's newest event, from the daemon's history and
// its instances' own recent events.
func lastEvents(rows map[string]*ProjectRow, events []controller.Event, statuses map[string]controller.Status) {
	see := func(e controller.Event) {
		if r := rows[projectOfID(e.Project)]; r != nil && e.Time.After(r.Last) {
			r.Last, r.LastWhat = e.Time, e.Message
		}
	}
	for _, e := range events {
		see(e)
	}
	for _, st := range statuses {
		for _, e := range st.Events {
			see(e)
		}
	}
}

// machinesOf is a project's machines: this one first, then by name.
func machinesOf(used map[string]bool, local string, hostOf func(string) string) []ProjectMachine {
	names := make([]string, 0, len(used))
	for m := range used {
		names = append(names, m)
	}
	slices.SortFunc(names, func(a, b string) int {
		if (a == local) != (b == local) {
			if a == local {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	out := make([]ProjectMachine, 0, len(names))
	for _, m := range names {
		pm := ProjectMachine{Name: m}
		if hostOf != nil {
			pm.Host = hostOf(m)
		}
		out = append(out, pm)
	}
	return out
}

// projectOfID is an instance ID's project: "shop.feat-x" is shop.
func projectOfID(id string) string {
	p, _, _ := strings.Cut(id, ".")
	return p
}
