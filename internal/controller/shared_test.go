package controller

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/wire"
)

var acme = wire.SharedServer{Team: "acme", Database: "app__1a2b3c4d5e6f", User: "dx_1a2b3c4d5e6f", Password: "s3cret"}

func TestRewriteConn_SharedServer_OwnerRoleAndDatabase(t *testing.T) {
	t.Parallel()
	d := &compose.Database{Name: "app", User: "app", Password: "pw", Env: compose.DefaultDatabaseEnv}
	to := dbConn{Name: "app__x", User: "dx_x", Password: "s3"}
	tests := []struct {
		name string
		env  string
		to   dbConn
		want string
	}{
		{"URL: user, password and path", "DATABASE_URL=postgres://app:pw@db:5432/app", to, "DATABASE_URL=postgres://dx_x:s3@db:5432/app__x"},
		{"URL with another user is left", "DATABASE_URL=postgres://other:pw@db:5432/app", to, "DATABASE_URL=postgres://other:pw@db:5432/app__x"},
		{"user variable", "PGUSER=app", to, "PGUSER=dx_x"},
		{"password variable", "POSTGRES_PASSWORD=pw", to, "POSTGRES_PASSWORD=s3"},
		{"database variable", "PGDATABASE=app", to, "PGDATABASE=app__x"},
		{"unrelated variable", "NAME=app", to, "NAME=app"},
		{"a password that isn't the file's is left", "PGPASSWORD=other", to, "PGPASSWORD=other"},
		{"no role (own server): only the name", "DATABASE_URL=postgres://app:pw@db:5432/app", dbConn{Name: "app__x"}, "DATABASE_URL=postgres://app:pw@db:5432/app__x"},
		{"no role: user kept", "PGUSER=app", dbConn{Name: "app__x"}, "PGUSER=app"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rewriteConn([]string{tt.env}, d, tt.to); got[0] != tt.want {
				t.Errorf("got %s, want %s", got[0], tt.want)
			}
		})
	}
}

// sharedOverlay is dbOverlay with the base on team acme's server for db.
func sharedOverlay(mode string, forks ...string) *Controller {
	o := dbOverlay(mode, forks...)
	o.base.shared["db"] = acme
	return o
}

func TestServiceSpec_SharedServer_EnvNamesOwnersRole(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		c    func() *Controller
		svc  string
		want []string
	}{
		{"base: the owner's database and role", func() *Controller { return sharedOverlay(compose.ModeCopy).base }, "api",
			[]string{"DATABASE_URL=postgres://dx_1a2b3c4d5e6f:s3cret@db:5432/app__1a2b3c4d5e6f", "NAME=app"}},
		{"overlay copy: the worktree's database beside the owner's", func() *Controller { return sharedOverlay(compose.ModeCopy, "api") }, "api",
			[]string{"DATABASE_URL=postgres://dx_1a2b3c4d5e6f:s3cret@db:5432/app__1a2b3c4d5e6f__feat_x", "NAME=app"}},
		{"overlay shared mode: the owner's database", func() *Controller { return sharedOverlay(compose.ModeShared, "api") }, "api",
			[]string{"DATABASE_URL=postgres://dx_1a2b3c4d5e6f:s3cret@db:5432/app__1a2b3c4d5e6f", "NAME=app"}},
		{"overlay with its own server: untouched", func() *Controller { return sharedOverlay(compose.ModeCopy, "api", "db") }, "api",
			[]string{"DATABASE_URL=postgres://app:pw@db:5432/app", "NAME=app"}},
		{"not on a team: untouched", func() *Controller { return dbOverlay(compose.ModeCopy).base }, "api",
			[]string{"DATABASE_URL=postgres://app:pw@db:5432/app", "NAME=app"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.c().serviceSpec(tt.svc).Env; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("env = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDatabaseEnv_SharedServer_URLWithOwnersRole(t *testing.T) {
	t.Parallel()
	o := sharedOverlay(compose.ModeCopy, "api")
	want := []string{"SW_DB_DB=app__1a2b3c4d5e6f", "DATABASE_URL=postgres://dx_1a2b3c4d5e6f:s3cret@localhost:35432/app__1a2b3c4d5e6f"}
	if got := o.base.DatabaseEnv(); !reflect.DeepEqual(got, want) {
		t.Errorf("base env = %v, want %v", got, want)
	}
	want = []string{"SW_DB_DB=app__1a2b3c4d5e6f__feat_x", "DATABASE_URL=postgres://dx_1a2b3c4d5e6f:s3cret@localhost:35432/app__1a2b3c4d5e6f__feat_x"}
	if got := o.DatabaseEnv(); !reflect.DeepEqual(got, want) {
		t.Errorf("overlay env = %v, want %v", got, want)
	}
	if ds := o.base.databases(); ds[0].Team != "acme" || ds[0].User != acme.User || ds[0].Name != acme.Database {
		t.Errorf("base status = %+v", ds[0])
	}
}

// teamNode answers UseShared as an agent where the owner is (or isn't) on a team.
type teamNode struct {
	*recNode
	res  wire.SharedServer
	asks int
}

func (n *teamNode) UseShared(_ context.Context, p wire.SharedParams) (wire.SharedServer, error) {
	n.asks++
	return n.res, n.do("share " + p.Spec.Service)
}

func (n *teamNode) RemoveProxy(_ context.Context, r wire.Ref) error {
	return n.do("unproxy " + r.Service)
}

type teamNodes map[string]Node

func (f teamNodes) Local() Node                          { return f["laptop"] }
func (f teamNodes) Get(name string) Node                 { return f[name] }
func (f teamNodes) Ensure(context.Context, string) error { return nil }
func (f teamNodes) Info(name string) NodeStatus          { return NodeStatus{Name: name, Connected: true} }
func (f teamNodes) Known(name string) bool               { return f[name] != nil }

func TestEnsureShared_TeamOrNot_RestartsUsersWhenItChanges(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		dbOn        string
		prev, res   wire.SharedServer
		wantAsks    int
		wantShared  bool
		wantDBReal  bool // box/db counted as running (the team's)
		wantRestart bool // api's container to be restarted
		proxied     bool // box/db held a proxy (db ran elsewhere)
		wantUnproxy bool // that proxy removed: it would answer to db too
	}{
		{"joins the team's server", "box", wire.SharedServer{}, acme, 1, true, true, true, false, true},
		{"not on a team: runs its own", "box", wire.SharedServer{}, wire.SharedServer{}, 1, false, false, false, false, false},
		{"already on it: nothing restarts", "box", acme, acme, 1, true, true, false, false, false},
		{"back on it from elsewhere: its proxy goes", "box", acme, acme, 1, true, true, false, true, true},
		{"left the team: its own server, users restart", "box", acme, wire.SharedServer{}, 1, false, false, true, false, false},
		{"placed here: no agent asked", "laptop", wire.SharedServer{}, acme, 0, false, false, false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := &callLog{}
			box := &teamNode{recNode: &recNode{name: "box", log: log}, res: tt.res}
			nodes := teamNodes{"laptop": &teamNode{recNode: &recNode{name: "laptop", log: log}}, "box": box}
			p := dbProject(compose.ModeCopy)
			p.Services["db"].Image = "postgres:18"
			c := New(Deps{Project: p, Nodes: nodes, Defaults: &defaults.File{
				Services: map[string]string{"db": "remote"}, Share: map[string]string{"db": defaults.ShareTeam}}})
			c.shared["db"] = tt.prev
			c.placement = map[string]string{"db": tt.dbOn, "api": "laptop", "worker": "laptop", "web": "laptop", "cron": "laptop"}
			c.running = map[string]bool{"laptop/api": true, "laptop/web": true}
			if tt.prev.Team != "" && !tt.proxied {
				c.running["box/db"] = true
			}
			if tt.proxied {
				c.applied["box/db"] = "laptop|demo"
			}
			if err := c.ensureShared(context.Background(), c.plan()); err != nil {
				t.Fatal(err)
			}
			if box.asks != tt.wantAsks {
				t.Errorf("asked the agent %d times, want %d", box.asks, tt.wantAsks)
			}
			if _, ok := c.sharedOf("db"); ok != tt.wantShared {
				t.Errorf("shared = %v, want %v", ok, tt.wantShared)
			}
			if c.running["box/db"] != tt.wantDBReal {
				t.Errorf("box/db running = %v, want %v", c.running["box/db"], tt.wantDBReal)
			}
			if restart := !c.running["laptop/api"]; restart != tt.wantRestart {
				t.Errorf("api restarts = %v, want %v", restart, tt.wantRestart)
			}
			if !c.running["laptop/web"] {
				t.Error("web doesn't use db but was restarted")
			}
			if unproxied := slices.Contains(log.calls, "box:unproxy db"); unproxied != tt.wantUnproxy {
				t.Errorf("db's proxy on box removed = %v, want %v (calls %v)", unproxied, tt.wantUnproxy, log.calls)
			}
		})
	}
}

func TestOverlayDatabase_SharedBase_MadeThroughAgent(t *testing.T) {
	t.Parallel()
	log := &callLog{}
	box := &sharedDBNode{teamNode: &teamNode{recNode: &recNode{name: "box", log: log}}}
	nodes := teamNodes{"laptop": &teamNode{recNode: &recNode{name: "laptop", log: log}}, "box": box}
	base := New(Deps{Project: dbProject(compose.ModeCopy), Nodes: nodes})
	base.placement["db"] = "box"
	base.shared["db"] = acme
	o := New(Deps{Project: dbProject(compose.ModeCopy), Base: base, Nodes: nodes})
	o.ident.Instance = "feat-x"
	o.forks["api"] = true
	if err := o.ensureDatabases(context.Background(), []string{"db"}); err != nil {
		t.Fatal(err)
	}
	if err := o.DropDatabases(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := []string{"box:create feat-x copy", "box:drop app__1a2b3c4d5e6f__feat_x"}
	if !reflect.DeepEqual(log.calls, want) {
		t.Errorf("calls = %v, want %v", log.calls, want)
	}
	if slices.ContainsFunc(log.calls, func(c string) bool { return c == "box:exec" }) {
		t.Error("exec'd into the team's server")
	}
}

type sharedDBNode struct{ *teamNode }

func (n *sharedDBNode) SharedDatabase(_ context.Context, p wire.SharedDatabaseParams) (wire.SharedDatabase, error) {
	if p.Project != "demo" || p.Service != "db" {
		return wire.SharedDatabase{}, n.do("wrong target " + p.Project + "/" + p.Service)
	}
	switch p.Op {
	case wire.SharedCreate:
		return wire.SharedDatabase{Created: true}, n.do("create " + p.Instance + " " + p.Mode)
	default:
		return wire.SharedDatabase{}, n.do(p.Op + " " + p.Name)
	}
}
