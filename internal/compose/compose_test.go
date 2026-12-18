package compose

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func load(t *testing.T, yml string) *Project {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(p, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	proj, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return proj
}

func TestLoad_FullService_ParsesPortsVolumesPlacement(t *testing.T) {
	t.Parallel()
	p := load(t, `
name: My_App
x-displacer: {remote: devbox}
services:
  web:
    build: ./web
    ports: ["8080:80", "127.0.0.1:9000:9000", "3000", {target: 443, published: "8443"}]
    expose: ["9229"]
    volumes: ["./src:/app", "cache:/cache:ro"]
  db:
    image: postgres
    x-displacer: {placement: remote}
volumes:
  cache: {}
`)
	if p.Name != "my_app" || p.Remote != "devbox" {
		t.Fatalf("name/remote = %q/%q", p.Name, p.Remote)
	}
	web := p.Services["web"]
	if !reflect.DeepEqual(web.Ports, []int{80, 443, 3000, 9000, 9229}) {
		t.Errorf("ports = %v", web.Ports)
	}
	want := []PortMapping{{Host: 8080, Container: 80}, {HostIP: "127.0.0.1", Host: 9000, Container: 9000}, {Host: 8443, Container: 443}}
	if !reflect.DeepEqual(web.Published, want) {
		t.Errorf("published = %+v", web.Published)
	}
	if !web.HasBind() || web.Volumes[1].Bind || !web.Volumes[1].RO {
		t.Errorf("volumes = %+v", web.Volumes)
	}
	if web.Build == nil || web.Build.Context != filepath.Join(p.Dir, "web") {
		t.Errorf("build = %+v", web.Build)
	}
	if web.Placement != "" || p.Services["db"].Placement != PlacementRemote {
		t.Errorf("placements = %s/%s", web.Placement, p.Services["db"].Placement)
	}
}

func TestStartOrder_DependsOn_DependenciesFirst(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  api: {image: a, depends_on: {db: {condition: service_healthy}, cache: {condition: service_started}}}
  cache: {image: c}
  db: {image: d}
  web: {image: w, depends_on: [api]}
`)
	got, err := p.StartOrder()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"cache", "db", "api", "web"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestLoad_Unsupported_Errors(t *testing.T) {
	t.Parallel()
	for name, yml := range map[string]string{
		"placement": "services: {a: {image: x, x-displacer: {placement: Cloud_VM}}}",
		"no image":  "services: {a: {command: hi}}",
		"bad dep":   "services: {a: {image: x, depends_on: [b]}}",
	} {
		t.Run(name, func(t *testing.T) {
			f := filepath.Join(t.TempDir(), "compose.yaml")
			if err := os.WriteFile(f, []byte(yml), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(f); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestLoad_EnvInterpolation_SubstitutesVariables(t *testing.T) {
	t.Setenv("DISPLACER_TEST_TAG", "16")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_PORT=5433\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "compose.yaml")
	yml := `
services:
  db:
    image: postgres:${DISPLACER_TEST_TAG}
    ports: ["${DB_PORT}:5432"]
    environment: {MODE: "${MODE:-dev}"}
`
	if err := os.WriteFile(f, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := Load(f)
	if err != nil {
		t.Fatal(err)
	}
	db := p.Services["db"]
	if db.Image != "postgres:16" {
		t.Errorf("image = %q", db.Image)
	}
	if want := []PortMapping{{Host: 5433, Container: 5432}}; !reflect.DeepEqual(db.Published, want) {
		t.Errorf("published = %+v", db.Published)
	}
	if want := []string{"MODE=dev"}; !reflect.DeepEqual(db.Env, want) {
		t.Errorf("env = %v", db.Env)
	}
}

func TestLoad_HTTPPort_PicksPublishedThenExposed(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  web: {image: x, ports: ["8080:80", "9000:9000"], expose: ["3000"]}
  worker: {image: x, expose: ["9229", "8080"]}
  db: {image: postgres, ports: ["15432:5432"]}
  cache: {image: redis, expose: ["6379"]}
  admin: {image: x, ports: ["15432:5432"], x-displacer: {http_port: 8081}}
  quiet: {image: x, ports: ["8080:80"], x-displacer: {http_port: none}}
  none: {image: x}
`)
	want := map[string]int{"web": 80, "worker": 8080, "db": 0, "cache": 0, "admin": 8081, "quiet": 0, "none": 0}
	for svc, port := range want {
		if got := p.Services[svc].HTTPPort; got != port {
			t.Errorf("%s: HTTPPort = %d, want %d", svc, got, port)
		}
	}
	if !reflect.DeepEqual(p.Services["admin"].Ports, []int{5432, 8081}) {
		t.Errorf("admin ports = %v, want the override added", p.Services["admin"].Ports)
	}
}

func TestLoad_VolumesMode_DefaultMoveFreshOrError(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  a: {image: x}
  b: {image: x, x-displacer: {volumes: fresh}}
`)
	if p.Services["a"].VolumeMode != VolumesMove || p.Services["b"].VolumeMode != VolumesFresh {
		t.Errorf("modes = %q, %q", p.Services["a"].VolumeMode, p.Services["b"].VolumeMode)
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "compose.yaml")
	_ = os.WriteFile(f, []byte("services:\n  a: {image: x, x-displacer: {volumes: copy}}\n"), 0o644)
	if _, err := Load(f); err == nil {
		t.Error("volumes: copy loaded")
	}
}

func TestLoad_Icon_ParsedOrError(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  a: {image: x}
  b: {image: x, x-displacer: {icon: redis}}
`)
	if got := p.Services["a"].Icon; got != "" {
		t.Errorf("a: icon %q, want none", got)
	}
	if got := p.Services["b"].Icon; got != "redis" {
		t.Errorf("b: icon %q, want redis", got)
	}
	f := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(f, []byte("services:\n  a: {image: x, x-displacer: {icon: \"<b>\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(f); err == nil {
		t.Error("icon: markup loaded")
	}
}

func TestLoad_SleepAndLimits_ParsedOrError(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  a: {image: x}
  b: {image: x, x-displacer: {sleep: never}, mem_limit: 512m, cpus: 0.5}
  c:
    image: x
    deploy: {resources: {limits: {memory: 2g, cpus: "1.5"}}}
`)
	tests := []struct {
		svc, sleep string
		memory     int64
		cpus       float64
	}{
		{"a", "", 0, 0},
		{"b", SleepNever, 512 << 20, 0.5},
		{"c", "", 2 << 30, 1.5},
	}
	for _, tt := range tests {
		s := p.Services[tt.svc]
		if s.Sleep != tt.sleep || s.Memory != tt.memory || s.CPUs != tt.cpus {
			t.Errorf("%s: sleep %q memory %d cpus %v, want %q %d %v", tt.svc, s.Sleep, s.Memory, s.CPUs, tt.sleep, tt.memory, tt.cpus)
		}
	}
	f := filepath.Join(t.TempDir(), "compose.yaml")
	_ = os.WriteFile(f, []byte("services:\n  a: {image: x, x-displacer: {sleep: always}}\n"), 0o644)
	if _, err := Load(f); err == nil {
		t.Error("sleep: always loaded")
	}
}

func TestLoad_User_ParsedAsGiven(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  a: {image: x}
  b: {image: x, user: "65532"}
  c: {image: x, user: "1000:1000"}
  d: {image: x, user: node}
`)
	tests := []struct{ svc, user string }{
		{"a", ""},
		{"b", "65532"},
		{"c", "1000:1000"},
		{"d", "node"},
	}
	for _, tt := range tests {
		if got := p.Services[tt.svc].User; got != tt.user {
			t.Errorf("%s: user %q, want %q", tt.svc, got, tt.user)
		}
	}
}

func TestLoad_PWD_IsComposeFileDirectory(t *testing.T) {
	yml := `
services:
  db:
    image: postgres:17
    environment: {HERE: "${PWD}"}
    volumes: [data:/var/lib/postgresql/data]
volumes:
  data:
    driver_opts: {o: bind, type: none, device: "${PWD}/data"}
`
	tests := []struct {
		name string
		load func(string) (*Project, error)
	}{
		{"process environment", Load},
		{"given environment", func(p string) (*Project, error) { return LoadEnv(p, map[string]string{"PWD": "/elsewhere"}) }},
		{"empty environment", func(p string) (*Project, error) { return LoadEnv(p, nil) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PWD", "/root")
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			f := filepath.Join(dir, "compose.yaml")
			if err := os.WriteFile(f, []byte(yml), 0o644); err != nil {
				t.Fatal(err)
			}
			p, err := tt.load(f)
			if err != nil {
				t.Fatal(err)
			}
			db := p.Services["db"]
			if want := []string{"HERE=" + dir}; !reflect.DeepEqual(db.Env, want) {
				t.Errorf("env = %v, want %v", db.Env, want)
			}
			if got, want := db.Volumes[0].Made.DriverOpts["device"], dir+"/data"; got != want {
				t.Errorf("device = %q, want %q", got, want)
			}
		})
	}
}
