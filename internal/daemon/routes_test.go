package daemon_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/demo"
)

// demoServer serves daemon.Routes over a demo world's Backend, its
// snapshot running until the test ends.
func demoServer(t *testing.T, scenario string) *httptest.Server {
	t.Helper()
	return demoServerWith(t, scenario, nil)
}

// demoServerWith is demoServer with more routes, as a build's Extension
// adds them.
func demoServerWith(t *testing.T, scenario string, more func(*http.ServeMux, *demo.Backend)) *httptest.Server {
	t.Helper()
	w, err := demo.Open(scenario)
	if err != nil {
		t.Fatal(err)
	}
	b := demo.NewBackend(w)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	notices, unwatch := b.Snapshot().Watch()
	wg.Go(func() { b.Run(ctx) })
	t.Cleanup(func() { cancel(); wg.Wait() })
	select { // the first whole read, so every test sees the whole world
	case <-notices:
	case <-time.After(5 * time.Second):
		t.Fatal("the demo's snapshot never read")
	}
	unwatch()
	mux := http.NewServeMux()
	daemon.Routes(mux, b)
	if more != nil {
		more(mux, b)
	}
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close) // before the snapshot stops: cleanups run last first
	return ts
}

func getJSON(t *testing.T, url string, v any) *http.Response {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("%s: %v", url, err)
	}
	return resp
}

func TestRoutes_ProblemScenario_LiveAndAttentionAgree(t *testing.T) {
	ts := demoServer(t, demo.Problem)
	var live daemon.Live
	getJSON(t, ts.URL+"/app/v1/live", &live)
	var problems []daemon.Problem
	getJSON(t, ts.URL+"/app/v1/attention", &problems)
	if live.State != daemon.LiveProblem || live.Problems != len(problems) || len(problems) == 0 {
		t.Fatalf("live %+v with %d problems", live, len(problems))
	}
	if !slices.ContainsFunc(problems, func(p daemon.Problem) bool { return p.Kind == daemon.ProblemMachine && p.Subject == "hetzner-2" }) {
		t.Errorf("hetzner-2 is not among %+v", problems)
	}
}

func TestRoutes_ProjectStatus_FromSnapshotWithAsOf(t *testing.T) {
	ts := demoServer(t, demo.Default)
	var info daemon.Info
	getJSON(t, ts.URL+"/v1/info", &info)
	if len(info.Projects) == 0 {
		t.Fatal("no projects in the demo world")
	}
	var st map[string]any
	resp := getJSON(t, ts.URL+"/v1/projects/"+info.Projects[0].Name, &st)
	if _, err := time.Parse(time.RFC3339Nano, resp.Header.Get(daemon.AsOfHeader)); err != nil {
		t.Errorf("as-of header %q: %v", resp.Header.Get(daemon.AsOfHeader), err)
	}
	resp = getJSON(t, ts.URL+"/v1/projects/"+info.Projects[0].Name+"?fresh=1", &st)
	if resp.Header.Get(daemon.AsOfHeader) != "" {
		t.Error("a fresh read says it came from the snapshot")
	}
}

func TestRoutes_DemoAction_RefusedAsBadRequest(t *testing.T) {
	ts := demoServer(t, demo.Default)
	resp, err := http.Post(ts.URL+"/v1/projects/shop/place", "application/json", strings.NewReader(`{"Service":"db","Placement":"local"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status %d, want 400", resp.StatusCode)
	}
}

func TestRoutes_Stream_StartsWithSnapshotNotice(t *testing.T) {
	ts := demoServer(t, demo.Default)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/app/v1/stream", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(resp.Body)
	if !sc.Scan() {
		t.Fatalf("no first line: %v", sc.Err())
	}
	var m daemon.StreamMessage
	if err := json.Unmarshal(sc.Bytes(), &m); err != nil || m.Type != daemon.StreamSnapshot {
		t.Fatalf("first line %s: %v", sc.Text(), err)
	}
}

func TestRoutes_Map_BaseLaidOutAndWorktreeShown(t *testing.T) {
	ts := demoServer(t, demo.Default)
	var a, b daemon.MapView
	getJSON(t, ts.URL+"/app/v1/map/shop", &a)
	if a.Version == "" || len(a.Layout.Hosts) == 0 || len(a.Layout.Containers) == 0 || a.Shown != "" {
		t.Fatalf("shop's map: version %q, %d hosts, %d containers, shown %q", a.Version, len(a.Layout.Hosts), len(a.Layout.Containers), a.Shown)
	}
	getJSON(t, ts.URL+"/app/v1/map/shop", &b)
	if a.Version != b.Version {
		t.Error("the same fleet laid out twice differs")
	}
	var info daemon.Info
	getJSON(t, ts.URL+"/v1/info", &info)
	for _, p := range info.Projects {
		if p.Project == "shop" && p.Instance != "base" {
			var w daemon.MapView
			getJSON(t, ts.URL+"/app/v1/map/"+p.Name, &w)
			if w.Version != a.Version || w.Shown != p.Instance {
				t.Errorf("%s's map: version %q, shown %q", p.Name, w.Version, w.Shown)
			}
			break
		}
	}
	resp, err := http.Get(ts.URL + "/app/v1/map/nope")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown project's map: %d", resp.StatusCode)
	}
}
