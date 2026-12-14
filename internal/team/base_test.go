package team

import (
	"slices"
	"testing"
)

func TestFindBase_RepoOrProject_Found(t *testing.T) {
	t.Parallel()
	st, err := Open(t.TempDir(), acme)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []Base{
		{Team: "acme", Repo: "acme/web", Project: "web", ID: BaseID("acme", "web")},
		{Team: "acme", Repo: "acme/api", Project: "api", ID: BaseID("acme", "api")},
		{Team: "globex", Repo: "globex/web", Project: "web", ID: BaseID("globex", "web")},
	} {
		if err := st.PutBase(b); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name, team, repo, project string
		wantID                    string
	}{
		{"by repo, any case", "acme", "Acme/API", "other", "team-acme.api"},
		{"by project", "acme", "", "web", "team-acme.web"},
		{"another team's", "globex", "", "web", "team-globex.web"},
		{"none", "acme", "acme/none", "none", ""},
		{"no such team", "initech", "acme/web", "web", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b, ok := st.FindBase(tt.team, tt.repo, tt.project)
			if ok != (tt.wantID != "") || b.ID != tt.wantID {
				t.Errorf("FindBase = %q, %v; want %q", b.ID, ok, tt.wantID)
			}
		})
	}
	if got := st.Bases(); len(got) != 3 || got[0].ID != "team-acme.api" {
		t.Errorf("Bases = %+v, want three sorted by ID", got)
	}
}

func TestDeleteBase_Joined_UnbindsAndPersists(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	st, err := Open(dir, acme)
	if err != nil {
		t.Fatal(err)
	}
	web := Base{Team: "acme", Project: "web", ID: BaseID("acme", "web")}
	api := Base{Team: "acme", Project: "api", ID: BaseID("acme", "api")}
	for _, b := range []Base{web, api} {
		if err := st.PutBase(b); err != nil {
			t.Fatal(err)
		}
	}
	for scoped, b := range map[string]Base{"a11ce0000000.web": web, "a11ce0000000.api": api, "b0b000000000.web": web} {
		if err := st.BindBase(scoped, b); err != nil {
			t.Fatal(err)
		}
	}
	if got := st.BaseBindingsOf("a11ce0000000"); !slices.Equal(got, []string{"a11ce0000000.api", "a11ce0000000.web"}) {
		t.Errorf("BaseBindingsOf = %v", got)
	}
	if ok, err := st.UnbindBase("a11ce0000000.api"); !ok || err != nil {
		t.Errorf("UnbindBase = %v, %v", ok, err)
	}
	if ok, err := st.UnbindBase("a11ce0000000.api"); ok || err != nil {
		t.Errorf("second UnbindBase = %v, %v", ok, err)
	}
	if err := st.DeleteBase("acme", "web"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir, acme)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Bases(); len(got) != 1 || got[0].ID != api.ID {
		t.Errorf("Bases after DeleteBase = %+v", got)
	}
	for _, scoped := range []string{"a11ce0000000.web", "b0b000000000.web"} {
		if _, ok := reopened.BoundBase(scoped); ok {
			t.Errorf("%s still joined to a deleted base", scoped)
		}
	}
}

func TestPutServer_Again_KeepsSuperuserAndMembers(t *testing.T) {
	t.Parallel()
	st, err := Open(t.TempDir(), acme)
	if err != nil {
		t.Fatal(err)
	}
	k := Key{Team: "acme", Project: "web", Service: "db"}
	if _, ok, err := st.MemberOn(k, "a11ce0000000", "pw-1"); ok || err != nil {
		t.Errorf("MemberOn before PutServer = %v, %v", ok, err)
	}
	srv, err := st.PutServer(k, "app", "postgres", "su-1")
	if err != nil || !srv.Base || srv.Superuser != "su-1" {
		t.Fatalf("PutServer = %+v, %v", srv, err)
	}
	m, ok, err := st.MemberOn(k, "a11ce0000000", "pw-1")
	if !ok || err != nil || m.Password != "pw-1" {
		t.Fatalf("MemberOn = %+v, %v, %v", m, ok, err)
	}
	if m, _, _ := st.MemberOn(k, "a11ce0000000", "pw-2"); m.Password != "pw-1" {
		t.Errorf("MemberOn again changed the password to %q", m.Password)
	}
	srv, err = st.PutServer(k, "app2", "admin", "su-2")
	if err != nil || srv.Superuser != "su-1" || srv.Database != "app2" || srv.User != "admin" {
		t.Errorf("PutServer again = %+v, %v", srv, err)
	}
	if got := st.ServersOf("a11ce0000000"); len(got) != 1 || got[0].Key != k {
		t.Errorf("ServersOf = %+v", got)
	}
	if got, ok := st.Server(k); !ok || len(got.Members) != 1 {
		t.Errorf("Server = %+v, %v", got, ok)
	}
}

func TestTeamOf_Owners_MachinesTeam(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		team  func() string
		owner string
		want  string
	}{
		{"an owner", acme, "a11ce0000000", "acme"},
		{"no owner", acme, "", ""},
		{"no team", nil, "a11ce0000000", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			st, err := Open(t.TempDir(), tt.team)
			if err != nil {
				t.Fatal(err)
			}
			if got := st.TeamOf(tt.owner); got != tt.want {
				t.Errorf("TeamOf(%q) = %q, want %q", tt.owner, got, tt.want)
			}
		})
	}
}

func TestBoundServices_Bound_ByService(t *testing.T) {
	t.Parallel()
	st, err := Open(t.TempDir(), acme)
	if err != nil {
		t.Fatal(err)
	}
	db := Key{Team: "acme", Project: "demo", Service: "db"}
	cache := Key{Team: "acme", Project: "demo", Service: "cache"}
	for _, k := range []Key{db, cache} {
		if _, _, err := st.Bind(k, "a11ce0000000", "a11ce0000000.demo", "app", "postgres"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := st.Bind(db, "b0b000000000", "b0b000000000.demo", "app", "postgres"); err != nil {
		t.Fatal(err)
	}
	got := st.BoundServices("a11ce0000000.demo")
	if len(got) != 2 || got["db"].Key != db || got["cache"].Key != cache {
		t.Errorf("BoundServices = %+v", got)
	}
	if got := st.BindingsOf("a11ce0000000"); !slices.Equal(got, []string{"a11ce0000000.demo/cache", "a11ce0000000.demo/db"}) {
		t.Errorf("BindingsOf = %v", got)
	}
}
