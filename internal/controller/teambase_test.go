package controller

import (
	"context"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/wire"
)

func TestRepoOfURL_Remotes_OwnerAndName(t *testing.T) {
	t.Parallel()
	tests := []struct{ url, want string }{
		{"https://github.com/acme/app.git", "acme/app"},
		{"https://github.com/acme/app", "acme/app"},
		{"git@github.com:acme/app.git", "acme/app"},
		{"ssh://git@github.com/acme/app.git", "acme/app"},
		{"https://gitlab.com/acme/app.git", ""},
		{"/srv/git/app.git", ""},
		{"file:///srv/git/app.git", ""},
		{"https://github.com/acme", ""},
	}
	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			if got := repoOfURL(tt.url); got != tt.want {
				t.Errorf("repoOfURL(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}
}

// baseNode answers TeamBase as an agent running (or not) a team's base.
type baseNode struct {
	*recNode
	res  wire.TeamBase
	asks []wire.TeamBaseParams
}

func (n *baseNode) TeamBase(_ context.Context, p wire.TeamBaseParams) (wire.TeamBase, error) {
	n.asks = append(n.asks, p)
	if p.Leave {
		return wire.TeamBase{Note: "you run your own base"}, nil
	}
	return n.res, nil
}

var acmeBase = wire.TeamBase{Team: "acme", Repo: "acme/app", Project: "demo", SHA: "1a2b3c4d5e6f7a8b",
	Services:  []string{"db", "api", "worker", "web", "cron", "only-on-main"},
	Databases: map[string]wire.SharedServer{"db": acme}}

func TestEnsureTeamBase_AgentAnswers_JoinsOrRunsOwn(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		res      wire.TeamBase
		ownBase  bool
		home     bool
		wantAsk  bool
		wantJoin bool
	}{
		{"the agent runs the team's base: joined", acmeBase, false, false, true, true},
		{"no team base there: own base", wire.TeamBase{}, false, false, true, false},
		{"this person runs their own: asks to leave", acmeBase, true, false, true, false},
		{"came up offline: not asked", acmeBase, false, true, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := &callLog{}
			box := &baseNode{recNode: &recNode{name: "box", log: log}, res: tt.res}
			nodes := teamNodes{"laptop": &teamNode{recNode: &recNode{name: "laptop", log: log}}, "box": box}
			c := New(Deps{Project: dbProject(compose.ModeCopy), Nodes: nodes, Remote: "box", Home: tt.home,
				Identity: instance.Identity{Project: "demo"}})
			c.ownBase = tt.ownBase
			c.ensureTeamBase(context.Background())
			if asked := len(box.asks) > 0; asked != tt.wantAsk {
				t.Fatalf("asked = %v, want %v", asked, tt.wantAsk)
			}
			if tt.wantAsk && box.asks[0].Leave != tt.ownBase {
				t.Errorf("leave = %v, want %v", box.asks[0].Leave, tt.ownBase)
			}
			_, info := c.TeamBase()
			if joined := info.Team != ""; joined != tt.wantJoin {
				t.Fatalf("joined = %v, want %v", joined, tt.wantJoin)
			}
			for _, svc := range []string{"db", "api", "web"} {
				onBox := c.placementOf(svc) == "box" && c.running[slot("box", svc)]
				if onBox != tt.wantJoin {
					t.Errorf("%s placed and running on box = %v, want %v", svc, onBox, tt.wantJoin)
				}
			}
			if _, ok := c.sharedOf("db"); ok != tt.wantJoin {
				t.Errorf("db on the team's server = %v, want %v", ok, tt.wantJoin)
			}
			if !tt.wantJoin {
				return
			}
			if _, err := c.Place(context.Background(), "api", "laptop"); err == nil || !strings.Contains(err.Error(), "team acme's base") {
				t.Errorf("moving a team service: err = %v, want refused", err)
			}
		})
	}
}

func TestTeamBase_Joined_PlanStartsNothingOfTheTeams(t *testing.T) {
	t.Parallel()
	log := &callLog{}
	box := &baseNode{recNode: &recNode{name: "box", log: log}, res: acmeBase}
	nodes := teamNodes{"laptop": &teamNode{recNode: &recNode{name: "laptop", log: log}}, "box": box}
	p := dbProject(compose.ModeCopy)
	p.Services["mine"] = &compose.Service{Name: "mine", Ports: []int{9000}} // not on main yet
	c := New(Deps{Project: p, Nodes: nodes, Remote: "box", Identity: instance.Identity{Project: "demo"}})
	c.placement["mine"] = "box"
	c.ensureTeamBase(context.Background())
	pl := c.plan()
	var starts []string
	for sl, w := range pl.slots {
		if w.real && !c.running[sl] {
			starts = append(starts, sl)
		}
	}
	if !slices.Equal(starts, []string{"box/mine"}) {
		t.Errorf("would start %v, want only box/mine", starts)
	}
	if env := c.DatabaseEnv(); slices.ContainsFunc(env, func(s string) bool { return strings.HasPrefix(s, "SW_DB_DB=") }) {
		t.Errorf("base env names main's database: %v", env)
	}
}

func TestTeamBase_Overlay_DatabaseIsCopyForOwnersRole(t *testing.T) {
	t.Parallel()
	log := &callLog{}
	box := &baseNode{recNode: &recNode{name: "box", log: log}, res: acmeBase}
	nodes := teamNodes{"laptop": &teamNode{recNode: &recNode{name: "laptop", log: log}}, "box": box}
	base := New(Deps{Project: dbProject(compose.ModeCopy), Nodes: nodes, Remote: "box", Identity: instance.Identity{Project: "demo"}})
	base.ensureTeamBase(context.Background())
	o := New(Deps{Project: dbProject(compose.ModeCopy), Base: base, Nodes: nodes,
		Identity: instance.Identity{Project: "demo", Instance: "feat-x"}})
	o.forks["api"] = true
	want := "DATABASE_URL=postgres://dx_1a2b3c4d5e6f:s3cret@db:5432/app__1a2b3c4d5e6f__feat_x"
	if env := o.serviceSpec("api").Env; env[0] != want {
		t.Errorf("fork's env = %v, want %s", env, want)
	}
}

// teamDBBox is an agent running the team's base, with main's database.
type teamDBBox struct {
	*dbBox
	asks []wire.TeamBaseParams
}

func (n *teamDBBox) TeamBase(_ context.Context, p wire.TeamBaseParams) (wire.TeamBase, error) {
	n.asks = append(n.asks, p)
	if p.Leave {
		return wire.TeamBase{Note: "you run your own base"}, nil
	}
	return acmeBase, nil
}

func TestHomeFromTeam_Offline_CopiesMainUnlessEmpty(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		empty    bool
		wantDump bool
		wantNote string
	}{
		{"copies main's database here", false, true, "a copy of main's app"},
		{"--empty starts without it", true, false, "without main's data (--empty)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := &callLog{}
			box := &teamDBBox{dbBox: newDBBox("box", log, acme)}
			box.dbs["app"] = "main's rows"
			laptop := newDBBox("laptop", log, wire.SharedServer{})
			c := New(Deps{Project: dbProject(compose.ModeCopy), Nodes: teamNodes{"laptop": laptop, "box": box},
				Remote: "box", Identity: instance.Identity{Project: "demo"}})
			c.ensureTeamBase(context.Background())
			if _, info := c.TeamBase(); info.Team == "" {
				t.Fatal("not joined to the team's base")
			}
			res := c.homeFromTeam(context.Background(), tt.empty)
			dumped := slices.Contains(log.calls, "box:dump app (main)")
			if dumped != tt.wantDump {
				t.Fatalf("dumped main = %v, want %v (calls %v)", dumped, tt.wantDump, log.calls)
			}
			if got := laptop.dbs["app"]; (got == "main's rows") != tt.wantDump {
				t.Errorf("laptop's app = %q", got)
			}
			if len(box.asks) < 2 || !box.asks[len(box.asks)-1].Leave {
				t.Errorf("didn't leave the team's base: %v", box.asks)
			}
			if tt.wantDump {
				restore := slices.Index(log.calls, "laptop:restore app")
				start := slices.IndexFunc(log.calls, func(s string) bool { return strings.HasPrefix(s, "laptop:run api") })
				if restore < 0 || (start >= 0 && start < restore) {
					t.Errorf("api started before main's copy was restored: %v", log.calls)
				}
			}
			var notes []string
			for _, r := range res {
				if r.Service == "db" {
					notes = r.Notes
				}
				if r.To != "laptop" {
					t.Errorf("%s went to %s", r.Service, r.To)
				}
			}
			if !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, tt.wantNote) }) {
				t.Errorf("db notes %q, want one saying %q", notes, tt.wantNote)
			}
		})
	}
}
