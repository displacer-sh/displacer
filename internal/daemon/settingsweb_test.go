package daemon_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/demo"
)

func putJSON(t *testing.T, url string, in, out any) *http.Response {
	t.Helper()
	body, _ := json.Marshal(in)
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		t.Fatal(err)
	}
	return resp
}

func settingOf(a daemon.SettingsAnswer, env string) daemon.Setting {
	for _, v := range a.Vars {
		if v.Env == env {
			return v
		}
	}
	return daemon.Setting{}
}

func TestSettings_Get_SourcesDefaultsAndPending(t *testing.T) {
	ts := demoServer(t, demo.Default)
	var a daemon.SettingsAnswer
	getJSON(t, ts.URL+"/app/v1/settings", &a)
	tests := []struct {
		env, value, def, source string
		readOnly, pending       bool
	}{
		{"DISPLACER_STATS_EVERY", "2s", "2s", daemon.SourceFile, false, true}, // the file moved it: waits for a restart
		{"DISPLACER_LOG_LEVEL", "INFO", "INFO", daemon.SourceEnvironment, true, false},
		{"DISPLACER_CONNECT_TIMEOUT", "20s", "20s", daemon.SourceDefault, false, false},
	}
	for _, tt := range tests {
		v := settingOf(a, tt.env)
		if v.Value != tt.value || (tt.def != "" && v.Default != tt.def) || v.Source != tt.source || v.ReadOnly != tt.readOnly || v.Pending != tt.pending || !v.Restart {
			t.Errorf("%s = %+v, want value %q default %q source %s readOnly %v pending %v", tt.env, v, tt.value, tt.def, tt.source, tt.readOnly, tt.pending)
		}
	}
	if a.EnvFile == "" || a.Daemon.Version == "" {
		t.Errorf("answer lacks the env file or the daemon's facts: %+v", a.Daemon)
	}
}

// TestSettings_Put_NodeNameSaved_HomeRefused: a new node name is saved for
// the next start, which takes over what this machine made under the old
// one; the config directory would leave the daemon out of the app's reach,
// so Settings neither shows nor writes it.
func TestSettings_Put_NodeNameSaved_HomeRefused(t *testing.T) {
	tests := []struct {
		env       string
		wantSaved bool
	}{
		{"DISPLACER_NODE", true},
		{"DISPLACER_CONFIG_DIR", false},
	}
	for _, tt := range tests {
		t.Run(tt.env, func(t *testing.T) {
			ts := demoServer(t, demo.Default)
			var res daemon.SettingsResult
			putJSON(t, ts.URL+"/app/v1/settings", daemon.SettingsRequest{Set: map[string]string{tt.env: "elsewhere"}}, &res)
			if tt.wantSaved {
				v := settingOf(res.Settings, tt.env)
				if len(res.Errors) != 0 || !slices.Equal(res.Saved, []string{tt.env}) || v.File != "elsewhere" || !v.Pending {
					t.Errorf("saved %v, errors %v, setting %+v; want saved, waiting for a restart", res.Saved, res.Errors, v)
				}
				return
			}
			if len(res.Saved) != 0 || len(res.Errors) != 1 || res.Errors[0].Var != tt.env {
				t.Errorf("saved %v, errors %v; want refused", res.Saved, res.Errors)
			}
			if settingOf(res.Settings, tt.env).Env != "" {
				t.Errorf("%s is shown", tt.env)
			}
		})
	}
}

func TestSettings_Put_ErrorsByVariableThenSaves(t *testing.T) {
	ts := demoServer(t, demo.Default)
	var res daemon.SettingsResult
	putJSON(t, ts.URL+"/app/v1/settings", daemon.SettingsRequest{Set: map[string]string{
		"DISPLACER_CONNECT_TIMEOUT": "soon", "DISPLACER_MEMORY_PRESSURE": "140"}}, &res)
	got := map[string]bool{}
	for _, e := range res.Errors {
		got[e.Var] = e.Message != ""
	}
	for _, v := range []string{"DISPLACER_CONNECT_TIMEOUT", "DISPLACER_MEMORY_PRESSURE"} {
		if !got[v] {
			t.Errorf("no error for %s: %+v", v, res.Errors)
		}
	}
	if len(res.Saved) != 0 || settingOf(res.Settings, "DISPLACER_CONNECT_TIMEOUT").File != "" {
		t.Errorf("a refused change was kept: %+v", res)
	}

	res = daemon.SettingsResult{} // a variable the environment sets can't be changed from here
	putJSON(t, ts.URL+"/app/v1/settings", daemon.SettingsRequest{Set: map[string]string{"DISPLACER_LOG_LEVEL": "DEBUG"}}, &res)
	if len(res.Errors) != 1 || res.Errors[0].Var != "DISPLACER_LOG_LEVEL" {
		t.Errorf("environment setting: %+v", res.Errors)
	}

	res = daemon.SettingsResult{}
	putJSON(t, ts.URL+"/app/v1/settings", daemon.SettingsRequest{Set: map[string]string{"DISPLACER_CONNECT_TIMEOUT": "45s"},
		Unset: []string{"DISPLACER_STATS_EVERY"}}, &res)
	if len(res.Errors) != 0 || len(res.Saved) != 2 {
		t.Fatalf("save: %+v", res)
	}
	if v := settingOf(res.Settings, "DISPLACER_CONNECT_TIMEOUT"); v.File != "45s" || !v.Pending || v.Source != daemon.SourceFile {
		t.Errorf("connect timeout after saving: %+v", v)
	}
	if v := settingOf(res.Settings, "DISPLACER_STATS_EVERY"); v.File != "" || v.Pending || v.Source != daemon.SourceDefault {
		t.Errorf("stats after unsetting: %+v", v)
	}
}

func TestTeam_Get_SummaryWithPeople(t *testing.T) {
	ts := demoServer(t, demo.Default)
	var v daemon.TeamView
	getJSON(t, ts.URL+"/v1/team", &v)
	if v.Name != "acme" || !v.InTeam || v.Personal || len(v.Members) != 5 || v.ControlAt == "" {
		t.Errorf("team = %+v", v)
	}
	admins := 0
	for _, m := range v.Members {
		if m.Admin {
			admins++
		}
	}
	if admins != 2 {
		t.Errorf("admins = %d, want 2", admins)
	}
}

func TestTeam_Get_TeamsOnlyWithTheirRoutes(t *testing.T) {
	tests := []struct {
		name string
		more func(*http.ServeMux, *demo.Backend)
		want bool
	}{
		{"open build", nil, false},
		{"with the team's routes", func(m *http.ServeMux, b *demo.Backend) { b.Actions(m) }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var v daemon.TeamView
			getJSON(t, demoServerWith(t, demo.Default, tt.more).URL+"/v1/team", &v)
			if v.Teams != tt.want {
				t.Errorf("teams = %v, want %v", v.Teams, tt.want)
			}
		})
	}
}

func TestAgents_GetAndSetUp_ReportFiles(t *testing.T) {
	ts := demoServer(t, demo.Default)
	var f daemon.AgentFiles
	getJSON(t, ts.URL+"/v1/projects/ledger/agents", &f)
	if !f.Known || f.Done || f.MCP {
		t.Fatalf("ledger before: %+v", f)
	}
	resp, err := http.Post(ts.URL+"/v1/projects/ledger/agents", "application/json", bytes.NewReader([]byte("{}")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var set daemon.AgentsSetUp
	if err := json.NewDecoder(resp.Body).Decode(&set); err != nil || len(set.Changes) != 3 {
		t.Fatalf("set up: %+v %v", set, err)
	}
	getJSON(t, ts.URL+"/v1/projects/ledger/agents", &f)
	if !f.Done {
		t.Errorf("ledger after: %+v", f)
	}
}
