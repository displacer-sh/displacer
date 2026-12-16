package daemon

import (
	"slices"
	"testing"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/maplayout"
)

// mapWorld is a base on this Mac and devbox, a worktree with its own api,
// and pg, a machine the project doesn't use.
func mapWorld() mapInputs {
	svc := func(name, on string, deps ...string) controller.ServiceStatus {
		return controller.ServiceStatus{Service: name, Placement: on, State: "running", DependsOn: deps}
	}
	return mapInputs{
		in: Info{Node: "laptop", Agents: []AgentInfo{
			{Name: "devbox", Connected: true, Path: "p2p"},
			{Name: "pg", Connected: true, Path: "relay"},
			{Name: "hub (hub)", Addr: "hub.example:7600", Connected: true, Path: "direct"},
		}},
		base: controller.Status{ID: "demo", Project: "demo", Services: []controller.ServiceStatus{
			svc("web", "laptop", "api"), svc("api", "devbox", "db"), svc("db", "devbox"), svc("gone", "", "db"),
		}},
		overlays: []controller.Status{
			{ID: "demo.feat", Project: "demo", Instance: "feat", Branch: "feat/login", State: controller.StateUp,
				Services: []controller.ServiceStatus{{Service: "api", Placement: "laptop", State: "running", Forked: true, DependsOn: []string{"db"}}}},
			{ID: "demo.old", Project: "demo", Instance: "old", State: controller.StateDown},
		},
		hostOf: func(string, bool) string { return "apple" },
	}
}

func TestBuildMap_World_HostsContainersAndLinks(t *testing.T) {
	t.Parallel()
	in, d := buildMap(mapWorld())
	var hosts []string
	for _, h := range in.Hosts {
		hosts = append(hosts, h.ID)
	}
	var ids []string
	for _, c := range in.Containers {
		ids = append(ids, c.ID)
	}
	slices.Sort(ids)
	tests := []struct {
		name string
		got  any
		want any
	}{
		{"hosts: this Mac first, then every other machine, used or not", hosts, []string{"laptop", "devbox", "pg"}},
		{"containers: placed ones and the worktree's own", ids, []string{"api", "api@feat", "db", "web"}},
		{"links: to every machine, with its kind", in.Links, []maplayout.Link{{A: "laptop", B: "devbox", Kind: maplayout.LinkP2P}, {A: "laptop", B: "pg", Kind: maplayout.LinkRelayed}}},
		{"a relayed link: the hub stands", in.Hub != nil && d.Hub != nil, true},
		{"not alone: there are servers", d.Alone, false},
		{"worktrees: main and the up one", len(d.Worktrees), 2},
		{"idle: the down one", d.Idle, 1},
		{"worktree hue", d.Worktrees[1].Hue, "wt2"},
		{"worktree branch", d.Worktrees[1].Branch, "feat/login"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !equalAny(tt.got, tt.want) {
				t.Errorf("got %v, want %v", tt.got, tt.want)
			}
		})
	}
}

func TestBuildMap_Lines_MainsAndTheWorktreesOwnCopy(t *testing.T) {
	t.Parallel()
	in, d := buildMap(mapWorld())
	tests := []struct {
		name string
		wt   string
		want [2]string
	}{
		{"main: web to api", mapMain, [2]string{"web", "api"}},
		{"main: api to db", mapMain, [2]string{"api", "db"}},
		{"worktree: web to its own api", "feat", [2]string{"web", "api@feat"}},
		{"worktree: its api to main's db", "feat", [2]string{"api@feat", "db"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !slices.Contains(d.Lines[tt.wt], tt.want) {
				t.Errorf("lines[%s] = %v, lacks %v", tt.wt, d.Lines[tt.wt], tt.want)
			}
		})
	}
	if len(in.Routes) != 4 {
		t.Errorf("routes %v, want the 4 distinct lines", in.Routes)
	}
}

func TestBuildMap_RelayedAndDown_HubAndBrokenBand(t *testing.T) {
	t.Parallel()
	src := mapWorld()
	src.base.Services[2].Placement = "pg" // db moves to pg, reached through the hub
	src.in.Agents[0] = AgentInfo{Name: "devbox", Why: "no answer"}
	in, d := buildMap(src)
	kinds := map[string]maplayout.LinkKind{}
	for _, l := range in.Links {
		kinds[l.B] = l.Kind
	}
	if kinds["pg"] != maplayout.LinkRelayed || kinds["devbox"] != maplayout.LinkDirect {
		t.Errorf("links %v: want pg relayed, down devbox kept as direct", in.Links)
	}
	if in.Hub == nil || d.Hub == nil || d.Hub.Addr != "hub.example:7600" {
		t.Errorf("hub %+v / %+v, want the team's hub on the map", in.Hub, d.Hub)
	}
	if !d.Hosts["devbox"].Down || d.Hosts["devbox"].Why != "no answer" {
		t.Errorf("devbox %+v, want down with its reason", d.Hosts["devbox"])
	}
}

func TestContainerID_Worktrees_Suffixed(t *testing.T) {
	t.Parallel()
	tests := []struct{ svc, wt, want string }{
		{"api", mapMain, "api"},
		{"api", "feat", "api@feat"},
	}
	for _, tt := range tests {
		if got := containerID(tt.svc, tt.wt); got != tt.want {
			t.Errorf("containerID(%q, %q) = %q, want %q", tt.svc, tt.wt, got, tt.want)
		}
	}
}

func equalAny(a, b any) bool {
	switch x := a.(type) {
	case []string:
		return slices.Equal(x, b.([]string))
	case []maplayout.Link:
		return slices.Equal(x, b.([]maplayout.Link))
	}
	return a == b
}

func TestBuildMap_Databases_OnTheirServerAndSync(t *testing.T) {
	t.Parallel()
	src := mapWorld()
	src.base.Databases = []controller.DatabaseStatus{{Service: "db", Engine: "postgres", Name: "app", State: "base"}}
	src.overlays[0].Databases = []controller.DatabaseStatus{{Service: "db", Engine: "postgres", Mode: "copy", Name: "app__feat", Base: "app", State: "created"}}
	src.overlays[0].Suggestions = &controller.Suggestions{Fork: map[string]string{"web": "changed"}}
	_, d := buildMap(src)
	dbs := d.Containers["db"].DBs
	if len(dbs) != 2 || dbs[0].Name != "app" || dbs[0].Branch != "main" || dbs[1].Name != "app__feat" || dbs[1].Branch != "feat/login" || dbs[1].Mode != "copy" {
		t.Errorf("db's databases: %+v", dbs)
	}
	if d.Containers["api"].DBs != nil {
		t.Error("api has databases")
	}
	if d.Worktrees[1].Sync != 1 || d.Worktrees[0].Sync != 0 {
		t.Errorf("sync: %d, %d", d.Worktrees[0].Sync, d.Worktrees[1].Sync)
	}
}

func TestBuildMap_MidMove_StandsOnItsTarget(t *testing.T) {
	t.Parallel()
	src := mapWorld()
	src.base.Services = append(src.base.Services,
		controller.ServiceStatus{Service: "docs", Placement: "pg", State: "missing", Busy: "moving to pg"},
		controller.ServiceStatus{Service: "stale", Placement: "pg", State: "missing"})
	in, d := buildMap(src)
	var on string
	for _, c := range in.Containers {
		if c.ID == "stale" {
			t.Errorf("a missing container that isn't on its way is shown")
		}
		if c.ID == "docs" {
			on = c.Host
		}
	}
	if on != "pg" {
		t.Fatalf("the moving container stands on %q, want pg", on)
	}
	if !d.Containers["docs"].OK {
		t.Errorf("a container on its way reads as crashed")
	}
	if got := d.Containers["docs"].Busy; got != "moving to pg" {
		t.Errorf("busy = %q, want moving to pg", got)
	}
}

// TestBuildMap_MissingInAnUpInstance_StandsDown is a service whose
// container is gone (a move that failed to restore it): attention calls
// it down, so the map shows it down where it belongs, with its card to
// start or move it again. In an instance that isn't up it stays off.
func TestBuildMap_MissingInAnUpInstance_StandsDown(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		state string
		shown bool
	}{{controller.StateUp, true}, {controller.StateDown, false}} {
		src := mapWorld()
		src.base.State = tt.state
		src.base.Services = append(src.base.Services, controller.ServiceStatus{Service: "postgres", Placement: "pg", State: "missing"})
		in, d := buildMap(src)
		on := ""
		for _, c := range in.Containers {
			if c.ID == "postgres" {
				on = c.Host
			}
		}
		if (on != "") != tt.shown || tt.shown && (on != "pg" || d.Containers["postgres"].OK) {
			t.Errorf("%s: on %q, ok %v; want shown %v on pg, not ok", tt.state, on, d.Containers["postgres"].OK, tt.shown)
		}
	}
}

func TestMapContainerOf_Fixed_SaysWhyItCannotMove(t *testing.T) {
	tests := []struct {
		name string
		svc  controller.ServiceStatus
		want string
	}{
		{"movable", controller.ServiceStatus{Service: "api"}, ""},
		{"team base", controller.ServiceStatus{Service: "db", Team: "acme"}, "team acme's base"},
		{"shared server", controller.ServiceStatus{Service: "db", Shared: "acme"}, "team acme's shared server"},
		{"bind mounts", controller.ServiceStatus{Service: "docs", BindMounts: true}, "tied to this machine by its bind mounts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mapContainerOf(tt.svc, tt.svc.Service, "main", "").Fixed; got != tt.want {
				t.Errorf("Fixed = %q, want %q", got, tt.want)
			}
		})
	}
}
