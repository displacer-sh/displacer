package daemon_test

import (
	"testing"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/demo"
	"displacer.sh/displacer/internal/wire"
)

func TestProjectsOf_Instances_AddedUpByProject(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	svc := func(name, node, state string, forked bool) controller.ServiceStatus {
		return controller.ServiceStatus{Service: name, Placement: node, State: state, Forked: forked}
	}
	in := daemon.Info{Node: "laptop", Projects: []daemon.ProjectInfo{
		{Name: "shop", Project: "shop", Instance: "base", Branch: "main", State: "up"},
		{Name: "shop.feat-x", Project: "shop", Instance: "feat-x", State: "up"},
		{Name: "shop.old", Project: "shop", Instance: "old", State: "down"},
		{Name: "docs", Project: "docs", Instance: "base", State: "up"},
	}}
	statuses := map[string]controller.Status{
		"shop": {Services: []controller.ServiceStatus{svc("web", "laptop", "running", false), svc("db", "box", "running", false),
			svc("cache", "box", "exited", false)}, Advice: []controller.AdviceItem{{}}},
		"shop.feat-x": {Services: []controller.ServiceStatus{svc("web", "box", "running", true), svc("db", "", "base", false)},
			Events: []controller.Event{{Time: t0.Add(time.Minute), Project: "shop.feat-x", Message: "web: forked"}}},
		"docs": {Services: []controller.ServiceStatus{svc("site", "laptop", "exited", false)}},
	}
	stats := daemon.Stats{Machines: []daemon.MachineSeries{
		{Name: "laptop", Samples: []wire.MachineStats{{Workloads: []wire.WorkloadStats{{Project: "shop", CPU: .5, MemUsed: 100}}}}},
		{Name: "box", Samples: []wire.MachineStats{{Workloads: []wire.WorkloadStats{{Project: "shop.feat-x", CPU: .25, MemUsed: 50}}}}},
	}}
	v := daemon.ProjectsOf(daemon.ProjectsInput{Info: in, Statuses: statuses, Stats: stats,
		Problems: []daemon.Problem{{Kind: daemon.ProblemInstance, Subject: "shop", What: "cache down", Down: []string{"cache"}}},
		Events:   []controller.Event{{Time: t0, Project: "shop", Message: "up"}},
		HostOf:   func(m string) string { return map[string]string{"laptop": "apple", "box": "hetzner"}[m] }})
	if len(v.Projects) != 2 {
		t.Fatalf("rows %+v", v.Projects)
	}
	shop, docs := v.Projects[0], v.Projects[1]
	if shop.Name != "shop" || shop.ID != "shop" || shop.Branch != "main" || shop.Health != daemon.HealthProblem ||
		shop.Problem != "cache down" || shop.Failed != 1 || shop.Advice != 1 {
		t.Errorf("shop %+v", shop)
	}
	if shop.Worktrees != 2 || shop.WorktreesUp != 1 || shop.Services != 4 || shop.ServicesUp != 3 {
		t.Errorf("shop counts %+v", shop)
	}
	if len(shop.Machines) != 2 || shop.Machines[0] != (daemon.ProjectMachine{Name: "laptop", Host: "apple"}) ||
		shop.Machines[1].Name != "box" {
		t.Errorf("shop machines %+v", shop.Machines)
	}
	if !shop.Measured || shop.CPU != .75 || shop.MemUsed != 150 {
		t.Errorf("shop usage %+v", shop)
	}
	if !shop.Last.Equal(t0.Add(time.Minute)) || shop.LastWhat != "web: forked" {
		t.Errorf("shop last %v %q", shop.Last, shop.LastWhat)
	}
	if docs.Health != daemon.HealthIdle || docs.Measured || !docs.Last.IsZero() || len(docs.Machines) != 0 {
		t.Errorf("docs %+v", docs)
	}
	tt := v.Totals
	if tt.Projects != 2 || tt.Services != 5 || tt.ServicesUp != 3 || tt.Machines != 2 || tt.Failed != 1 || tt.Worktrees != 2 {
		t.Errorf("totals %+v", tt)
	}
}

func TestRoutes_Projects_DemoHasFiguresAndProblems(t *testing.T) {
	ts := demoServer(t, demo.Problem)
	var v daemon.ProjectsView
	getJSON(t, ts.URL+"/app/v1/projects", &v)
	if len(v.Projects) != 20 || v.Totals.Projects != 20 || !v.Totals.Measured || v.Totals.Failed == 0 {
		t.Fatalf("totals %+v over %d rows", v.Totals, len(v.Projects))
	}
	for _, r := range v.Projects {
		if r.Name == "ledger" && r.Health != daemon.HealthProblem {
			t.Errorf("ledger %+v", r)
		}
		if r.Name == "shop" && (r.Branch != "main" || r.Last.IsZero() || !r.Measured || len(r.Machines) == 0) {
			t.Errorf("shop %+v", r)
		}
	}
}
