package node

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/team"
)

// purgeFixture is a machine where alice and bob are on team acme and both
// use its shared demo/db, and each runs things of their own.
func purgeFixture(t *testing.T) (*Runtime, *fakeDocker, *team.Store) {
	t.Helper()
	f, d := newFakeDocker(t)
	st, err := team.Open(t.TempDir(), func() string { return "acme" })
	if err != nil {
		t.Fatal(err)
	}
	k := teamKey()
	for _, o := range []string{alice, bob} {
		if _, _, err := st.Bind(k, o, o+".demo", "app", "postgres"); err != nil {
			t.Fatal(err)
		}
	}
	r := New(d, "box", nil, Options{Owned: true, Teams: st, ReadyTimeout: 5 * time.Second})
	own := func(o, project, service, role string, running bool) {
		l := r.labels(o+"."+project, service, role)
		f.add(r.containerName(o+"."+project, service, role), l, running)
	}
	own(alice, "demo", "api", "service", true)
	own(alice, "demo.feat", "api", "service", false) // a fork, asleep
	own(alice, "demo", "web", "proxy", true)
	own(bob, "demo", "api", "service", true)
	f.add(r.sharedContainer(k), map[string]string{LabelProject: teamProject(k), LabelNode: "box", LabelService: "db", LabelRole: "service"}, true)
	for _, p := range []string{alice + ".demo", alice + ".demo.feat", bob + ".demo", teamProject(k)} {
		f.networks[r.netName(p)] = map[string]string{LabelProject: p, LabelNode: "box"}
	}
	for _, v := range []string{"dx_" + alice + ".demo_pgdata", "dx_" + bob + ".demo_pgdata", "dx_" + teamProject(k) + "_pgdata"} {
		f.volumes[v] = true
	}
	for _, i := range []string{alice + "/demo-api:dev", bob + "/demo-api:dev", "postgres:17"} {
		f.images[i] = true
	}
	return r, f, st
}

func teamKey() team.Key { return team.Key{Team: "acme", Project: "demo", Service: "db"} }

// fakePostgres answers a shared server's psql: alice's role and the
// databases it owns, until they are dropped.
func fakePostgres(f *fakeDocker) {
	dbs := []string{"app__" + alice, "app__" + alice + "__feat"}
	role := true
	f.psql = func(_, sql string) string {
		switch {
		case strings.HasPrefix(sql, "SELECT 1 FROM pg_roles"):
			if role && strings.Contains(sql, alice) {
				return "1"
			}
		case strings.HasPrefix(sql, "SELECT d.datname"):
			if strings.Contains(sql, alice) {
				return strings.Join(dbs, "\n")
			}
		case strings.HasPrefix(sql, "DROP DATABASE"):
			dbs = slices.DeleteFunc(dbs, func(db string) bool { return strings.Contains(sql, `"`+db+`"`) })
		case strings.HasPrefix(sql, "DROP ROLE"):
			role = false
		case sql == "SELECT 1":
			return "1"
		}
		return ""
	}
}

func TestPurge_Person_RemovesEverythingOfTheirsOnly(t *testing.T) {
	r, f, st := purgeFixture(t)
	fakePostgres(f)
	got, err := r.Purge(context.Background(), alice)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Projects, []string{"demo", "demo.feat"}) || got.Containers != 3 || got.Networks != 2 ||
		got.Volumes != 1 || got.Images != 1 || got.Databases != 2 || got.Roles != 1 || got.Bindings != 1 {
		t.Errorf("purged %+v", got)
	}
	for name, c := range f.containers {
		if c.labels[LabelOwner] == alice {
			t.Errorf("alice's container %s stays", name)
		}
	}
	if len(f.containers) != 2 { // bob's api, and the team's server bob still uses
		t.Errorf("containers left: %v", keys(f.containers))
	}
	for _, set := range []map[string]bool{f.volumes, f.images} {
		for n := range set {
			if strings.Contains(n, alice) {
				t.Errorf("%s stays", n)
			}
		}
	}
	if len(f.networks) != 2 || len(f.volumes) != 2 || len(f.images) != 2 {
		t.Errorf("networks %v, volumes %v, images %v", keys(f.networks), keys(f.volumes), keys(f.images))
	}
	var sql []string
	for _, e := range f.ran {
		sql = append(sql, strings.Join(e.cmd, " "))
	}
	all := strings.Join(sql, "\n")
	for _, want := range []string{`ALTER ROLE "dx_` + alice + `" NOLOGIN`, "pg_terminate_backend",
		`DROP DATABASE IF EXISTS "app__` + alice + `" WITH (FORCE)`, `DROP DATABASE IF EXISTS "app__` + alice + `__feat"`,
		`DROP ROLE IF EXISTS "dx_` + alice + `"`} {
		if !strings.Contains(all, want) {
			t.Errorf("no %q in:\n%s", want, all)
		}
	}
	if strings.Index(all, "NOLOGIN") > strings.Index(all, "DROP DATABASE") {
		t.Error("databases dropped before the role was locked out")
	}
	if len(st.BindingsOf(alice)) != 0 || len(st.ServersOf(alice)) != 0 {
		t.Errorf("store keeps alice: bindings %v, servers %d", st.BindingsOf(alice), len(st.ServersOf(alice)))
	}
	if len(st.BindingsOf(bob)) != 1 {
		t.Errorf("bob lost his place: %v", st.BindingsOf(bob))
	}

	again, err := r.Purge(context.Background(), alice)
	if err != nil {
		t.Fatalf("second purge: %v", err)
	}
	if len(again.Projects) != 0 || again.Containers+again.Networks+again.Volumes+again.Images+again.Databases+again.Roles+again.Bindings != 0 {
		t.Errorf("second purge removed %+v", again)
	}
}

func TestPurge_TeamsServerGone_RoleKeptForTheNextTry(t *testing.T) {
	r, f, st := purgeFixture(t)
	fakePostgres(f)
	srv := f.containers[r.sharedContainer(teamKey())]
	delete(f.containers, srv.name)
	got, err := r.Purge(context.Background(), alice)
	if err == nil || !strings.Contains(err.Error(), "isn't here") {
		t.Fatalf("err = %v", err)
	}
	if got.Containers != 3 || len(st.ServersOf(alice)) != 1 {
		t.Errorf("purged %+v; servers listing alice: %d, want 1", got, len(st.ServersOf(alice)))
	}
	f.add(srv.name, srv.labels, true) // the server is back
	got, err = r.Purge(context.Background(), alice)
	if err != nil || got.Databases != 2 || got.Roles != 1 || len(st.ServersOf(alice)) != 0 {
		t.Errorf("retry: %+v, %v", got, err)
	}
}

func TestPurge_BadOwner_Refused(t *testing.T) {
	owned := New(nil, "box", nil, Options{Owned: true})
	for _, o := range []string{"", "a11ce", "A11CE0000000", "a11ce0000000.x", "*"} {
		if _, err := owned.Purge(context.Background(), o); err == nil {
			t.Errorf("purge %q: no error", o)
		}
	}
	if _, err := New(nil, "laptop", nil, Options{}).Purge(context.Background(), alice); err == nil {
		t.Error("a laptop purged someone")
	}
}

func keys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
