package node

import (
	"io"
	"log/slog"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/team"
	"displacer.sh/displacer/internal/wire"
)

func TestMainServer_Callers_OnlyAMemberJoinedToTheBase(t *testing.T) {
	st, err := team.Open(t.TempDir(), func() string { return "acme" })
	if err != nil {
		t.Fatal(err)
	}
	k := team.Key{Team: "acme", Project: "team-acme.app", Service: "db"}
	if _, err := st.PutServer(k, "app", "app", "su"); err != nil {
		t.Fatal(err)
	}
	b := team.Base{Team: "acme", Repo: "acme/app", Project: "app", ID: "team-acme.app", SHA: "abc",
		Services: []string{"db", "api"}, Databases: map[string]team.Key{"db": k}}
	if err := st.PutBase(b); err != nil {
		t.Fatal(err)
	}
	if err := st.BindBase("o1.app", b); err != nil {
		t.Fatal(err)
	}
	r := &Runtime{opts: Options{Teams: st, Owned: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	tests := []struct {
		name, owner, project, service string
		wantErr                       string
	}{
		{"a member joined to the base", "o1", "app", "db", ""},
		{"a member who runs their own base", "o2", "app", "db", "isn't on team acme's base"},
		{"not a database server", "o1", "app", "api", "isn't a database server"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, db, err := r.mainServer(t.Context(), tt.owner, wire.DBStream{Project: tt.project, Service: tt.service, Main: true})
			if tt.wantErr == "" {
				if err != nil || db != "app" {
					t.Fatalf("mainServer = %q, %v; want main's app", db, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
		})
	}
	if _, err := r.RestoreDB(t.Context(), "o1", wire.DBStream{Project: "app", Service: "db", Main: true}, strings.NewReader("")); err == nil {
		t.Error("restoring into main's database was allowed")
	}
}
