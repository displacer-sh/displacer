package controller

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/changes"
	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/datastore/engines"
	"displacer.sh/displacer/internal/instance"
)

func TestOverlayDatabaseName_Instances_SafeAndBounded(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("feature-", 10)
	tests := []struct {
		base, inst, want string
	}{
		{"app", "feat-login", "app__feat_login"},
		{"app", "wt-v2", "app__wt_v2"},
		{"App", "x.y", "App__x_y"}, // the base's name is the user's, kept as is
	}
	for _, tt := range tests {
		if got := OverlayDatabaseName(tt.base, tt.inst); got != tt.want {
			t.Errorf("OverlayDatabaseName(%q, %q) = %q, want %q", tt.base, tt.inst, got, tt.want)
		}
	}
	a, b := OverlayDatabaseName("app", long+"a"), OverlayDatabaseName("app", long+"b")
	if len(a) != pgMaxIdent || len(b) != pgMaxIdent || a == b {
		t.Errorf("long names: %q (%d), %q (%d); want distinct, %d bytes", a, len(a), b, len(b), pgMaxIdent)
	}
	if !strings.HasPrefix(a, "app__feature_feature_") {
		t.Errorf("long name %q lost its readable prefix", a)
	}
}

func TestRewriteDatabaseEnv_KnownVariables_PointAtOverlay(t *testing.T) {
	t.Parallel()
	keys := append(append([]string(nil), compose.DefaultDatabaseEnv...), "APP_DB")
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"name", "POSTGRES_DB=app", "POSTGRES_DB=app__feat"},
		{"pgdatabase", "PGDATABASE=app", "PGDATABASE=app__feat"},
		{"custom", "APP_DB=app", "APP_DB=app__feat"},
		{"url", "DATABASE_URL=postgres://u:p@db:5432/app?sslmode=disable", "DATABASE_URL=postgres://u:p@db:5432/app__feat?sslmode=disable"},
		{"postgresql url", "DATABASE_URL=postgresql://db/app", "DATABASE_URL=postgresql://db/app__feat"},
		{"other database", "DB_NAME=analytics", "DB_NAME=analytics"},
		{"other url", "DATABASE_URL=postgres://db/analytics", "DATABASE_URL=postgres://db/analytics"},
		{"other scheme", "DATABASE_URL=mysql://db/app", "DATABASE_URL=mysql://db/app"},
		{"unlisted variable", "NAME=app", "NAME=app"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RewriteDatabaseEnv([]string{tt.in}, pgEngine, keys, "app", "app__feat")
			if got[0] != tt.want {
				t.Errorf("got %q, want %q", got[0], tt.want)
			}
		})
	}
}

// dbProject is api and worker on db's database app, with a web caller of
// api and a cron that opts out of forking.
func dbProject(mode string) *compose.Project {
	p := testProject("api", "worker", "web", "cron")
	p.Services["db"] = &compose.Service{Name: "db", Ports: []int{5432},
		Published: []compose.PortMapping{{Host: 35432, Container: 5432}},
		Database:  &compose.Database{Engine: compose.EnginePostgres, Name: "app", Mode: mode, User: "app", Password: "pw", Env: compose.DefaultDatabaseEnv}}
	p.Services["api"].DependsOn = []string{"db"}
	p.Services["api"].Env = []string{"DATABASE_URL=postgres://app:pw@db:5432/app", "NAME=app"}
	p.Services["worker"].Env = []string{"PGDATABASE=app", "DB=db:5432"}
	p.Services["web"].DependsOn = []string{"worker"}
	p.Services["cron"].DependsOn = []string{"db"}
	p.Services["cron"].Fork = compose.ForkNever
	return p
}

func dbOverlay(mode string, forks ...string) *Controller {
	nodes := fakeNodes{local: "laptop"}
	base := New(Deps{Project: dbProject(mode), Nodes: nodes})
	o := New(Deps{Project: dbProject(mode), Base: base, Nodes: nodes,
		Identity: instance.Identity{Project: "demo", Instance: "feat-x"}})
	for _, f := range forks {
		o.forks[f] = true
	}
	return o
}

func TestSuggest_SharedDatabase_ForksUsersTogether(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		mode  string
		forks []string
		want  map[string]string
	}{
		{"copy: the other user and its caller follow; fork: never stays", compose.ModeCopy, []string{"api"},
			map[string]string{"worker": "shares database app__feat_x with api", "web": "calls a changed or forked service"}},
		{"shared: nothing to keep together", compose.ModeShared, []string{"api"}, map[string]string{}},
		{"own server: nothing to keep together", compose.ModeCopy, []string{"api", "db"}, map[string]string{}},
		{"no forks: no database of its own yet", compose.ModeCopy, nil, map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := dbOverlay(tt.mode, tt.forks...)
			got := o.suggest(changes.Report{}).Fork
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("fork suggestions = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestServiceSpec_ForkedDatabaseUser_EnvRewritten(t *testing.T) {
	t.Parallel()
	o := dbOverlay(compose.ModeCopy, "api", "worker")
	if got, want := o.serviceSpec("api").Env, []string{"DATABASE_URL=postgres://app:pw@db:5432/app__feat_x", "NAME=app"}; !reflect.DeepEqual(got, want) {
		t.Errorf("api env = %v, want %v", got, want)
	}
	if got, want := o.serviceSpec("worker").Env, []string{"PGDATABASE=app__feat_x", "DB=db:5432"}; !reflect.DeepEqual(got, want) {
		t.Errorf("worker env = %v, want %v", got, want)
	}
	if got := o.base.serviceSpec("api").Env; got[0] != "DATABASE_URL=postgres://app:pw@db:5432/app" {
		t.Errorf("base api env = %v; the base must keep its database", got)
	}
	if got := dbOverlay(compose.ModeShared, "api").serviceSpec("api").Env; got[0] != "DATABASE_URL=postgres://app:pw@db:5432/app" {
		t.Errorf("shared mode env = %v; want the base's database", got)
	}
}

func TestDatabaseEnv_OverlayAndBase_URLOnBasePort(t *testing.T) {
	t.Parallel()
	o := dbOverlay(compose.ModeCopy, "api")
	want := []string{"SW_DB_DB=app__feat_x", "DATABASE_URL=postgres://app:pw@localhost:35432/app__feat_x"}
	if got := o.DatabaseEnv(); !reflect.DeepEqual(got, want) {
		t.Errorf("overlay env = %v, want %v", got, want)
	}
	want = []string{"SW_DB_DB=app", "DATABASE_URL=postgres://app:pw@localhost:35432/app"}
	if got := o.base.DatabaseEnv(); !reflect.DeepEqual(got, want) {
		t.Errorf("base env = %v, want %v", got, want)
	}
}

func TestDatabases_Status_States(t *testing.T) {
	t.Parallel()
	o := dbOverlay(compose.ModeCopy, "api")
	ds := o.databases()
	if len(ds) != 1 || ds[0].State != DBNotNeeded || ds[0].Name != "app__feat_x" || ds[0].Base != "app" ||
		!reflect.DeepEqual(ds[0].Users, []string{"api"}) {
		t.Errorf("before creation: %+v", ds)
	}
	o.dbs["db"] = "app__feat_x"
	if ds := o.databases(); ds[0].State != DBCreated {
		t.Errorf("after creation: %+v", ds)
	}
	if ds := o.base.databases(); ds[0].State != DBBase || ds[0].Name != "app" || len(ds[0].Users) != 3 {
		t.Errorf("base: %+v", ds)
	}
}

// cacheOverlay is api on a Valkey cache, forked in feat-x, whose database
// number the server picked: ref 7 for the name 0__feat_x.
func cacheOverlay() *Controller {
	mk := func() *compose.Project {
		p := testProject("api")
		v, _ := engines.Named("valkey")
		p.Services["cache"] = &compose.Service{Name: "cache", Ports: []int{6379},
			Published: []compose.PortMapping{{Host: 36379, Container: 6379}},
			Database:  &compose.Database{Engine: "valkey", Name: "0", Mode: compose.ModeFresh, Env: v.Info().Env}}
		p.Services["api"].DependsOn = []string{"cache"}
		p.Services["api"].Env = []string{"REDIS_URL=redis://cache:6379/0", "REDIS_DB=0"}
		return p
	}
	nodes := fakeNodes{local: "laptop"}
	base := New(Deps{Project: mk(), Nodes: nodes})
	o := New(Deps{Project: mk(), Base: base, Nodes: nodes,
		Identity: instance.Identity{Project: "demo", Instance: "feat-x"}})
	o.forks["api"] = true
	o.dbs["cache"], o.dbRefs["cache"] = "0__feat_x", "7"
	return o
}

func TestServiceSpec_EngineRef_ClientsGetTheRefNotTheName(t *testing.T) {
	t.Parallel()
	o := cacheOverlay()
	want := []string{"REDIS_URL=redis://cache:6379/7", "REDIS_DB=7"}
	if got := o.serviceSpec("api").Env; !reflect.DeepEqual(got, want) {
		t.Errorf("api env = %v, want %v", got, want)
	}
	env := o.DatabaseEnv()
	if !slices.Contains(env, "SW_DB_CACHE=7") || !slices.Contains(env, "REDIS_URL=redis://localhost:36379/7") {
		t.Errorf("env file = %v; want the ref and a REDIS_URL on the published port", env)
	}
}
