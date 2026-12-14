package daemon

import (
	"testing"
	"time"

	"displacer.sh/displacer/internal/controller"
)

func TestAttention_Cases_Problems(t *testing.T) {
	t.Parallel()
	down := time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)
	base := ProjectInfo{Name: "shop", Project: "shop", Instance: "base", State: "up"}
	wt := ProjectInfo{Name: "shop.feat", Project: "shop", Instance: "feat", Branch: "feat/x", State: "up"}
	svc := func(name, state, at string, forked bool) controller.ServiceStatus {
		return controller.ServiceStatus{Service: name, State: state, Placement: at, Forked: forked}
	}
	tests := []struct {
		name     string
		in       Info
		statuses map[string]controller.Status
		stats    Stats
		want     []Problem
	}{
		{
			name:     "all well",
			in:       Info{Node: "mac", Projects: []ProjectInfo{base}},
			statuses: map[string]controller.Status{"shop": {Services: []controller.ServiceStatus{svc("api", "running", "mac", false)}}},
			want:     []Problem{},
		},
		{
			name: "docker unreachable",
			in:   Info{Node: "mac"},
			stats: Stats{Machines: []MachineSeries{
				{Name: "mac", Error: "Cannot connect to the Docker daemon"},
				{Name: "box", Error: "its displacer predates stats"},
			}},
			want: []Problem{{Kind: ProblemDocker, Subject: "mac", What: "Docker isn't reachable", Why: "Cannot connect to the Docker daemon"}},
		},
		{
			name: "machine down, hub ignored, its services counted and the instance not blamed for an exit",
			in: Info{Node: "mac", Projects: []ProjectInfo{base, wt}, Agents: []AgentInfo{
				{Name: "box", DownSince: down, Why: "no answer", Fix: "turn it on"},
				{Name: "hub (hub)"},
				{Name: "new", Connecting: true},
			}},
			statuses: map[string]controller.Status{
				"shop":      {Services: []controller.ServiceStatus{svc("db", "running", "box", false)}},
				"shop.feat": {Services: []controller.ServiceStatus{svc("db", "exited", "box", false), svc("api", "running", "box", true)}},
			},
			want: []Problem{{Kind: ProblemMachine, Subject: "box", What: "unreachable", Why: "no answer", Fix: "turn it on", Services: 2, Since: down}},
		},
		{
			name: "failed instance",
			in:   Info{Projects: []ProjectInfo{{Name: "shop", Project: "shop", Instance: "base", State: "failed", Why: "compose: bad file; line 3"}}},
			want: []Problem{{Kind: ProblemInstance, Subject: "shop", Instance: "shop", What: "compose: bad file", Why: "compose: bad file; line 3"}},
		},
		{
			name: "exited service of a worktree's own, busy and waiting ones skipped",
			in:   Info{Projects: []ProjectInfo{wt}},
			statuses: map[string]controller.Status{"shop.feat": {Services: []controller.ServiceStatus{
				{Service: "api", State: "exited", Status: "Exited (1) 2 minutes ago", Forked: true},
				{Service: "web", State: "exited", Busy: "rebuilding", Forked: true},
				{Service: "q", State: controller.StateWaiting, Forked: true},
				{Service: "db", State: "exited"}, // the base's: not the worktree's problem
			}}},
			want: []Problem{{Kind: ProblemInstance, Subject: "shop", Instance: "shop.feat", Branch: "feat/x", What: "api exited 1", Down: []string{"api"}}},
		},
		{
			name: "starting instance is on its way",
			in:   Info{Projects: []ProjectInfo{{Name: "shop", Project: "shop", Instance: "base", State: "starting"}}},
			statuses: map[string]controller.Status{"shop": {Services: []controller.ServiceStatus{
				{Service: "api", State: "exited"},
			}}},
			want: []Problem{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Attention(tt.in, tt.statuses, tt.stats)
			if len(got) != len(tt.want) {
				t.Fatalf("got %d problems %+v, want %+v", len(got), got, tt.want)
			}
			for i := range got {
				g, w := got[i], tt.want[i]
				if g.Kind != w.Kind || g.Subject != w.Subject || g.Instance != w.Instance || g.Branch != w.Branch ||
					g.What != w.What || g.Why != w.Why || g.Fix != w.Fix || g.Services != w.Services ||
					!g.Since.Equal(w.Since) || len(g.Down) != len(w.Down) {
					t.Errorf("problem %d = %+v, want %+v", i, g, w)
				}
			}
		})
	}
}

func TestLiveOf_Cases_State(t *testing.T) {
	t.Parallel()
	up := ProjectInfo{Name: "shop", Project: "shop", Instance: "base", State: "up"}
	moving := map[string]controller.Status{"shop": {Services: []controller.ServiceStatus{
		{Service: "db", Busy: "moving to box"}, {Service: "api", Busy: "rebuilding"},
	}}}
	tests := []struct {
		name     string
		in       Info
		statuses map[string]controller.Status
		problems int
		want     string
		work     []Work
	}{
		{name: "idle", in: Info{Projects: []ProjectInfo{up}}, want: LiveIdle, work: []Work{}},
		{name: "a move, with its agent", in: Info{Projects: []ProjectInfo{up},
			CodingAgents: []CodingAgent{{Client: "claude-code", Instance: "shop"}}}, statuses: moving,
			want: LiveWorking, work: []Work{{Instance: "shop", Doing: "moving to box", Service: "db", Agent: "claude-code"}}},
		{name: "starting beats a busy service", in: Info{Projects: []ProjectInfo{{Name: "shop", State: "starting"}}},
			statuses: moving, want: LiveWorking, work: []Work{{Instance: "shop", Doing: "starting"}}},
		{name: "problem beats work", in: Info{Projects: []ProjectInfo{up}}, statuses: moving, problems: 1,
			want: LiveProblem, work: []Work{{Instance: "shop", Doing: "moving to box", Service: "db"}}},
		{name: "hub down", in: Info{Agents: []AgentInfo{{Name: "hub (hub)"}}}, want: LiveProblem, work: []Work{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LiveOf(tt.in, tt.statuses, make([]Problem, tt.problems), time.Time{})
			if got.State != tt.want {
				t.Errorf("state %q, want %q", got.State, tt.want)
			}
			if len(got.Work) != len(tt.work) {
				t.Fatalf("work %+v, want %+v", got.Work, tt.work)
			}
			for i := range got.Work {
				if got.Work[i] != tt.work[i] {
					t.Errorf("work %d = %+v, want %+v", i, got.Work[i], tt.work[i])
				}
			}
		})
	}
}
