package daemon_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/demo"
)

func postJSON(t *testing.T, url, body string, v any) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if v != nil {
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
			t.Fatalf("%s: %v", url, err)
		}
	}
	return resp
}

func TestMachines_ProblemScenario_HostAndWhyDown(t *testing.T) {
	ts := demoServer(t, demo.Problem)
	var ms []daemon.MachineView
	getJSON(t, ts.URL+"/v1/machines", &ms)
	by := map[string]daemon.MachineView{}
	for _, m := range ms {
		by[m.Name] = m
	}
	if h := by["hetzner-1"]; h.Host != "hetzner" || h.Why != "" {
		t.Errorf("hetzner-1 = %+v, want host hetzner and no why", h)
	}
	if h := by["hetzner-2"]; h.Connected || h.Why == "" || h.Fix == "" {
		t.Errorf("hetzner-2 = %+v, want down with why and fix", h)
	}
}

func TestDrain_Requests_RefusedOrTried(t *testing.T) {
	ts := demoServer(t, demo.Default)
	tests := []struct {
		name, machine, body string
		code                int
		want                string
	}{
		{"no to", "hetzner-1", `{}`, http.StatusBadRequest, "say which machine"},
		{"to itself", "hetzner-1", `{"to":"hetzner-1"}`, http.StatusBadRequest, "already"},
		{"unknown machine", "nope", `{"to":"devbox"}`, http.StatusNotFound, "no machine named nope"},
		{"unknown to", "hetzner-1", `{"to":"nope"}`, http.StatusBadRequest, "no machine named nope"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out map[string]string
			resp := postJSON(t, ts.URL+"/v1/machines/"+tt.machine+"/drain", tt.body, &out)
			if resp.StatusCode != tt.code || !strings.Contains(out["error"], tt.want) {
				t.Errorf("code %d, %v; want %d and %q", resp.StatusCode, out, tt.code, tt.want)
			}
		})
	}
	// The demo moves nothing, so every service of yours there fails, by name.
	var res daemon.DrainResult
	if resp := postJSON(t, ts.URL+"/v1/machines/edge-fra/drain", `{"to":"local"}`, &res); resp.StatusCode != http.StatusOK {
		t.Fatalf("code %d", resp.StatusCode)
	}
	if len(res.Moved) != 0 || len(res.Failed) == 0 {
		t.Fatalf("drain edge-fra = %+v, want every service failed", res)
	}
	for _, f := range res.Failed {
		if f.Instance == "" || f.Service == "" || !strings.Contains(f.Error, "demo") {
			t.Errorf("failure %+v", f)
		}
	}
}

func TestMachineOffer_Demo_SixWords(t *testing.T) {
	ts := demoServer(t, demo.Default)
	var of struct {
		Name  string   `json:"name"`
		Words []string `json:"words"`
	}
	if resp := postJSON(t, ts.URL+"/v1/machines/offer", `{"name":"lab","addr":"lab.local:7443","code":"Zx8"}`, &of); resp.StatusCode != http.StatusOK {
		t.Fatalf("code %d", resp.StatusCode)
	}
	if of.Name != "lab" || len(of.Words) != 6 {
		t.Errorf("offer = %+v", of)
	}
}
