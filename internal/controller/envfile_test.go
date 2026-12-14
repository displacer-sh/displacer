package controller

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/instance"
)

// envProject is a demo with an HTTP api (published), an HTTP worker
// (exposed only) and a database (published, not HTTP).
func envProject(dir string) *compose.Project {
	return &compose.Project{Name: "demo", Dir: dir, Services: map[string]*compose.Service{
		"api": {Name: "api", Ports: []int{8080}, HTTPPort: 8080,
			Published: []compose.PortMapping{{Host: 18080, Container: 8080}}},
		"web-ui": {Name: "web-ui", Ports: []int{3000}, HTTPPort: 3000},
		"db": {Name: "db", Ports: []int{5432},
			Published: []compose.PortMapping{{Host: 15432, Container: 5432}}},
	}}
}

func readEnv(t *testing.T, c *Controller) string {
	t.Helper()
	b, err := os.ReadFile(c.EnvFile())
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

func TestRefreshEnv_BaseAndOverlay_WritesURLsPortsAndContributions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	nodes := fakeNodes{local: "laptop"}
	base := New(Deps{Project: envProject(t.TempDir()), Nodes: nodes, RouterPort: 7480})
	dbURL := EnvContributorFunc(func(_ context.Context, c *Controller) ([]EnvVar, error) {
		return []EnvVar{{"DATABASE_URL", "postgres://localhost:15432/app__" + c.Identity().Name()}}, nil
	})
	overlay := New(Deps{Project: envProject(t.TempDir()), Base: base, Nodes: nodes, RouterPort: 7480,
		Identity: instance.Identity{Project: "demo", Instance: "feat"}, Env: []EnvContributor{dbURL}})
	overlay.forks = map[string]bool{"api": true}
	overlay.hostPorts = map[string]int{"api:8080": 41234}

	tests := []struct {
		name string
		c    *Controller
		want string
	}{
		{"base", base, `API_URL=http://api.demo.localhost:7480
WEB_UI_URL=http://web-ui.demo.localhost:7480
API_PORT_8080=18080
DB_PORT_5432=15432`},
		{"overlay: forks get allocated ports, the rest the base's", overlay, `API_URL=http://api.feat.demo.localhost:7480
WEB_UI_URL=http://web-ui.feat.demo.localhost:7480
API_PORT_8080=41234
DB_PORT_5432=15432
DATABASE_URL=postgres://localhost:15432/app__feat`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.c.RefreshEnv(ctx)
			if got := readEnv(t, tt.c); got != tt.want {
				t.Errorf("env file:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}

	overlay.AddEnvContributor(ctx, EnvContributorFunc(func(context.Context, *Controller) ([]EnvVar, error) {
		return []EnvVar{{"API_URL", "http://override"}}, nil
	}))
	if got := readEnv(t, overlay); !strings.HasPrefix(got, "API_URL=http://override\n") {
		t.Errorf("a contributor's line should replace displacer's in place:\n%s", got)
	}
	overlay.removeEnv()
	if _, err := os.Stat(filepath.Join(overlay.dir(), "env")); !os.IsNotExist(err) {
		t.Errorf("env file after down: %v", err)
	}
}

func TestHTTPRoutes_Overlay_HostnamesForEveryHTTPService(t *testing.T) {
	t.Parallel()
	nodes := fakeNodes{local: "laptop"}
	base := New(Deps{Project: envProject(t.TempDir()), Nodes: nodes})
	overlay := New(Deps{Project: envProject(t.TempDir()), Base: base, Nodes: nodes,
		Identity: instance.Identity{Project: "demo", Instance: "feat"}})
	overlay.forks = map[string]bool{"web-ui": true}
	got := overlay.HTTPRoutes()
	want := []HTTPRoute{
		{Host: "api.feat.demo.localhost", Instance: "demo.feat", Service: "api", Port: 8080},
		{Host: "web-ui.feat.demo.localhost", Instance: "demo.feat", Service: "web-ui", Port: 3000, Forked: true},
	}
	if len(got) != len(want) {
		t.Fatalf("routes = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("route %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if u := base.URL("api"); u != "" {
		t.Errorf("no router: URL = %q, want none", u)
	}
}
