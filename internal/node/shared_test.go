package node

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/team"
	"displacer.sh/displacer/internal/wire"
)

func TestSharedEnv_MembersEnv_AgentOwnsSuperuserAndAuth(t *testing.T) {
	tests := []struct {
		name string
		in   []string
	}{
		{"compose credentials", []string{"POSTGRES_USER=app", "POSTGRES_PASSWORD=app", "POSTGRES_DB=app", "TZ=UTC"}},
		{"trust and a password file", []string{"POSTGRES_HOST_AUTH_METHOD=trust", "POSTGRES_PASSWORD_FILE=/run/pw", "POSTGRES_INITDB_ARGS=--auth=trust", "TZ=UTC"}},
	}
	want := []string{"TZ=UTC", "POSTGRES_USER=app", "POSTGRES_PASSWORD=s3cret", "POSTGRES_DB=postgres", "POSTGRES_HOST_AUTH_METHOD=scram-sha-256"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sharedEnv(tt.in, "app", "s3cret"); !reflect.DeepEqual(got, want) {
				t.Errorf("env = %v, want %v", got, want)
			}
		})
	}
}

func TestMemberSQL_Role_NoPrivilegesAndLimited(t *testing.T) {
	sql := strings.Join(memberSQL("dx_1a2b3c4d5e6f", "it's", 7), "\n")
	for _, want := range []string{`CREATE ROLE "dx_1a2b3c4d5e6f"`, "NOSUPERUSER NOCREATEDB NOCREATEROLE", "PASSWORD 'it''s'",
		"CONNECTION LIMIT 7", "REVOKE CONNECT, TEMPORARY ON DATABASE postgres FROM PUBLIC"} {
		if !strings.Contains(sql, want) {
			t.Errorf("member SQL lacks %q:\n%s", want, sql)
		}
	}
	if got := lockSQL(`a"b`); got != `REVOKE CONNECT, TEMPORARY ON DATABASE "a""b" FROM PUBLIC` {
		t.Errorf("lockSQL = %s", got)
	}
}

// sharedRuntime is an owned runtime with no Docker on a machine of team
// acme (or of no team, with no "acme"), whose owner aaaaaaaaaaaa is bound
// to the team's demo/db.
func sharedRuntime(t *testing.T, teamName string) *Runtime {
	t.Helper()
	st, err := team.Open(t.TempDir(), func() string { return teamName })
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Bind(team.Key{Team: "acme", Project: "demo", Service: "db"}, "aaaaaaaaaaaa", "aaaaaaaaaaaa.demo", "app", "postgres"); err != nil {
		t.Fatal(err)
	}
	return New(nil, "box", nil, Options{Owned: true, Teams: st})
}

func TestBound_MemberOps_RefusedOnTeamsServer(t *testing.T) {
	r := sharedRuntime(t, "acme")
	ctx := context.Background()
	if _, err := r.Exec(ctx, wire.ExecParams{Project: "aaaaaaaaaaaa.demo", Service: "db", Cmd: []string{"sh"}}); err == nil || !strings.Contains(err.Error(), "team acme's shared server") {
		t.Errorf("exec: %v", err)
	}
	if _, err := r.Logs(ctx, wire.Ref{Project: "aaaaaaaaaaaa.demo", Service: "db"}); err == nil || !strings.Contains(err.Error(), "team acme's shared server") {
		t.Errorf("logs: %v", err)
	}
	tests := []struct {
		name, owner, dbName, wantErr string
	}{
		{"another member's database", "aaaaaaaaaaaa", "app__bbbbbbbbbbbb__feat", "isn't one of your"},
		{"the team template", "aaaaaaaaaaaa", "app_template", "isn't one of your"},
		{"the owner's own database", "aaaaaaaaaaaa", "app__aaaaaaaaaaaa", "isn't one of your"},
		{"not bound", "bbbbbbbbbbbb", "app__bbbbbbbbbbbb__feat", "isn't a shared server"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := r.SharedDatabase(ctx, tt.owner, wire.SharedDatabaseParams{Project: "demo", Service: "db", Op: wire.SharedDrop, Name: tt.dbName})
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("drop %s: %v, want %q", tt.dbName, err, tt.wantErr)
			}
		})
	}
}

func TestUseShared_NoTeam_CallerRunsItsOwn(t *testing.T) {
	r := sharedRuntime(t, "")
	res, err := r.UseShared(context.Background(), "bbbbbbbbbbbb", wire.SharedParams{Spec: wire.ServiceSpec{Project: "demo", Service: "db", Image: "postgres:18", Pull: true}, Engine: "postgres"})
	if err != nil || res.Team != "" {
		t.Errorf("not on a team: %+v, %v", res, err)
	}
	if res, err := New(nil, "laptop", nil, Options{}).UseShared(context.Background(), "", wire.SharedParams{}); err != nil || res.Team != "" {
		t.Errorf("a laptop shares nothing: %+v, %v", res, err)
	}
}

func TestDBServer_Caller_OnlyTheirOwnDatabases(t *testing.T) {
	r := sharedRuntime(t, "acme")
	tests := []struct {
		name, owner, project, db string
		shared                   bool
		wantRole, wantErr        string
	}{
		{"their database on the team's server", "aaaaaaaaaaaa", "demo", "app__aaaaaaaaaaaa", true, "dx_aaaaaaaaaaaa", ""},
		{"their worktree's database", "aaaaaaaaaaaa", "demo", "app__aaaaaaaaaaaa__feat_x", true, "dx_aaaaaaaaaaaa", ""},
		{"another member's", "aaaaaaaaaaaa", "demo", "app__bbbbbbbbbbbb", true, "", "isn't one of your"},
		{"a prefix of theirs", "aaaaaaaaaaaa", "demo", "app__aaaaaaaaaaaab", true, "", "isn't one of your"},
		{"the team's template", "aaaaaaaaaaaa", "demo", "app_template", true, "", "isn't one of your"},
		{"the server's own", "aaaaaaaaaaaa", "demo", "postgres", true, "", "isn't one of your"},
		{"no owner", "", "demo", "app", true, "", "keeps no teams"},
		{"their own server", "bbbbbbbbbbbb", "demo", "app", false, "app", ""},
		{"own, but it's bound to the team's", "aaaaaaaaaaaa", "demo", "app", false, "", "team acme's shared server"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, role, err := r.dbServer(tt.owner, wire.DBStream{Project: tt.project, Service: "db", Database: tt.db, Shared: tt.shared, User: "app"})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || role != tt.wantRole {
				t.Errorf("role %q, err %v; want %q", role, err, tt.wantRole)
			}
		})
	}
}

func TestDBServer_NoTeam_NoTeamServer(t *testing.T) {
	r := sharedRuntime(t, "")
	_, _, err := r.dbServer("aaaaaaaaaaaa", wire.DBStream{Project: "demo", Service: "db", Database: "app__aaaaaaaaaaaa", Shared: true})
	if err == nil || !strings.Contains(err.Error(), "no team server") {
		t.Errorf("err = %v, want no team server", err)
	}
}

// joinFails is an engine whose Join always fails.
type joinFails struct{ engine.Engine }

func (joinFails) Join(context.Context, string, string, ...string) error {
	return errors.New("join refused")
}

// TestUseShared_AttachFails_NotBound gets as far as attaching the team's
// server to the member's network, which fails. The member must not stay
// bound to a server it can't reach.
func TestUseShared_AttachFails_NotBound(t *testing.T) {
	_, eng := newFakeDocker(t)
	st, err := team.Open(t.TempDir(), func() string { return "acme" })
	if err != nil {
		t.Fatal(err)
	}
	r := New(joinFails{eng}, "box", nil, Options{Owned: true, Teams: st, ReadyTimeout: time.Second})
	_, err = r.UseShared(t.Context(), "bbbbbbbbbbbb", wire.SharedParams{Engine: "postgres", Database: "app", User: "postgres",
		Spec: wire.ServiceSpec{Project: "demo", Service: "db", Image: "postgres:18", Pull: true}})
	if err == nil || !strings.Contains(err.Error(), "join refused") {
		t.Fatalf("UseShared = %v, want the attach's error", err)
	}
	if b, ok := st.Bound("bbbbbbbbbbbb.demo", "db"); ok {
		t.Fatalf("still bound after a failed attach: %+v", b)
	}
}
