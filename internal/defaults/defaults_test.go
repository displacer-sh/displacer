package defaults

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
)

func TestParse_Files_ServicesOrError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		in        string
		want      map[string]string
		wantShare map[string]string
		wantErr   string
	}{
		{name: "roles", in: "services:\n  db: remote\n  api: local\n  ml: gpu-box\n", want: map[string]string{"db": "remote", "api": "local", "ml": "gpu-box"}},
		{name: "empty file", in: "", want: map[string]string{}},
		{name: "comments only", in: "# nothing yet\n", want: map[string]string{}},
		{name: "not a role", in: "services:\n  db: Box.lan\n", wantErr: "services.db"},
		{name: "unknown key", in: "servics:\n  db: remote\n", wantErr: "servics"},
		{name: "shared", in: "services:\n  db: {on: remote, share: team}\n  api: local\n", want: map[string]string{"db": "remote", "api": "local"},
			wantShare: map[string]string{"db": ShareTeam}},
		{name: "mapping without share", in: "services:\n  db:\n    on: remote\n", want: map[string]string{"db": "remote"}},
		{name: "share what", in: "services:\n  db: {on: remote, share: everyone}\n", wantErr: "share"},
		{name: "unknown entry key", in: "services:\n  db: {on: remote, shared: team}\n", wantErr: "shared"},
		{name: "mapping without on", in: "services:\n  db: {share: team}\n", wantErr: "services.db"},
		{name: "prefer", in: "services:\n  search: {on: remote, prefer: remote}\n", want: map[string]string{"search": "remote"}},
		{name: "prefer what", in: "services:\n  search: {on: remote, prefer: always}\n", wantErr: "prefer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Parse([]byte(tt.in))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(f.Services, tt.want) {
				t.Errorf("services = %v, want %v", f.Services, tt.want)
			}
			if tt.wantShare == nil {
				tt.wantShare = map[string]string{}
			}
			if !reflect.DeepEqual(f.Share, tt.wantShare) {
				t.Errorf("share = %v, want %v", f.Share, tt.wantShare)
			}
		})
	}
}

func TestParse_Environment_ProjectAndPerService(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		in      string
		want    map[string]string // service -> EnvironmentOf
		wantErr string
	}{
		{name: "none", in: "services:\n  db: remote\n", want: map[string]string{"db": ""}},
		{name: "project", in: "environment: dev\nservices:\n  db: remote\n", want: map[string]string{"db": "dev"}},
		{name: "service overrides", in: "environment: dev\nservices:\n  db: remote\n  api: {on: remote, environment: staging}\n",
			want: map[string]string{"db": "dev", "api": "staging"}},
		{name: "bad project name", in: "environment: Dev!\n", wantErr: "environment"},
		{name: "bad service name", in: "services:\n  api: {on: remote, environment: \"a b\"}\n", wantErr: "services.api.environment"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Parse([]byte(tt.in))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for svc, want := range tt.want {
				if got := f.EnvironmentOf(svc); got != want {
					t.Errorf("%s: environment %q, want %q", svc, got, want)
				}
			}
			dir := t.TempDir()
			if err := Write(dir, f); err != nil {
				t.Fatal(err)
			}
			back, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			for svc, want := range tt.want {
				if got := back.EnvironmentOf(svc); got != want {
					t.Errorf("after a round trip, %s: environment %q, want %q", svc, got, want)
				}
			}
		})
	}
}

func TestWriteLoad_RoundTrip_SameServices(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if f, err := Load(dir); f != nil || err != nil {
		t.Fatalf("missing file: %v, %v", f, err)
	}
	in := &File{Services: map[string]string{"db": "remote", "api": "local", "ml": "gpu"}, Share: map[string]string{"db": ShareTeam},
		Prefer: map[string]string{"db": PreferRemote, "ml": PreferLocal}}
	if err := Write(dir, in); err != nil {
		t.Fatal(err)
	}
	out, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Prefer, in.Prefer) || out.Preference("api") != PreferEither {
		t.Errorf("prefer = %v, want %v", out.Prefer, in.Prefer)
	}
	if !reflect.DeepEqual(out.Services, in.Services) || !reflect.DeepEqual(out.Share, in.Share) {
		t.Errorf("read back %v %v, want %v %v", out.Services, out.Share, in.Services, in.Share)
	}
}

func TestRoles_SaveLoad_RoundTripAndGitignored(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r, err := LoadRoles(dir)
	if err != nil || len(r) != 0 {
		t.Fatalf("no roles yet: %v, %v", r, err)
	}
	if err := SaveRoles(dir, Roles{"remote": "devbox", "gpu": "box"}); err != nil {
		t.Fatal(err)
	}
	if r, _ = LoadRoles(dir); r["remote"] != "devbox" || r["gpu"] != "box" {
		t.Errorf("roles = %v", r)
	}
	if !exists(dir + "/.displacer/.gitignore") {
		t.Error(".displacer/.gitignore not written")
	}
}

func TestInfer_Services_Suggestions(t *testing.T) {
	t.Parallel()
	named := []compose.Volume{{Source: "data", Target: "/data"}}
	bind := []compose.Volume{{Source: "/src", Target: "/app", Bind: true}}
	cache := []compose.Volume{{Source: "gocache", Target: "/cache", Cache: true}}
	source := compose.Volume{Source: "/src", Target: "/app", Bind: true, Sync: true}
	tests := []struct {
		name       string
		svc        compose.Service
		haveRemote bool
		want       string // placement
		wantSource string
		wantReason string // substring
	}{
		{name: "postgres goes remote", svc: compose.Service{Image: "postgres:17-alpine"}, haveRemote: true, want: Remote, wantReason: "postgres"},
		{name: "bitnami postgresql goes remote", svc: compose.Service{Image: "bitnami/postgresql:16"}, haveRemote: true, want: Remote},
		{name: "confluent kafka goes remote", svc: compose.Service{Image: "confluentinc/cp-kafka:7"}, haveRemote: true, want: Remote, wantReason: "kafka"},
		{name: "redis by digest goes remote", svc: compose.Service{Image: "redis@sha256:abc"}, haveRemote: true, want: Remote},
		{name: "mongodb goes remote", svc: compose.Service{Image: "mongodb/mongodb-community-server"}, haveRemote: true, want: Remote},
		{name: "a store with no server stays local", svc: compose.Service{Image: "postgres:17"}, want: Local, wantReason: "names no server"},
		{name: "a store bind-mounting stays local", svc: compose.Service{Image: "postgres:17", Volumes: bind}, haveRemote: true, want: Local, wantReason: "bind-mounts"},
		{name: "a build stays local", svc: compose.Service{Build: &compose.Build{Context: "."}}, haveRemote: true, want: Local, wantReason: "built"},
		{name: "a build with named volumes stays local", svc: compose.Service{Build: &compose.Build{Context: "."}, Volumes: named}, haveRemote: true, want: Local},
		{name: "named volumes go remote", svc: compose.Service{Image: "grafana/grafana", Volumes: named}, haveRemote: true, want: Remote, wantReason: "named volumes"},
		{name: "only a cache stays local", svc: compose.Service{Image: "golang:1", Volumes: cache}, haveRemote: true, want: Local, wantReason: "app image"},
		{name: "a cache beside data goes remote", svc: compose.Service{Image: "acme/x", Volumes: append(cache, named...)}, haveRemote: true, want: Remote, wantReason: "named volumes"},
		{name: "mounted source with volumes stays local", svc: compose.Service{Image: "node:22", Volumes: append(named, source)}, haveRemote: true, want: Local, wantReason: "source mounted"},
		{name: "a store mounting its init scripts goes remote", svc: compose.Service{Image: "postgres:17", Volumes: append(named, source)}, haveRemote: true, want: Remote, wantReason: "postgres"},
		{name: "x-displacer.database goes remote", svc: compose.Service{Image: "acme/db", Database: &compose.Database{}}, haveRemote: true, want: Remote},
		{name: "an app image stays local", svc: compose.Service{Image: "nginx:1"}, haveRemote: true, want: Local},
		{name: "a lookalike name stays local", svc: compose.Service{Image: "acme/postgresqlproxy"}, haveRemote: true, want: Local},
		{name: "x-displacer.placement wins", svc: compose.Service{Image: "nginx", Placement: "pg-box"}, want: "pg-box", wantSource: FromCompose},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := tt.svc
			s.Name = "svc"
			got := Infer(&compose.Project{Services: map[string]*compose.Service{"svc": &s}}, tt.haveRemote)["svc"]
			wantSource := tt.wantSource
			if wantSource == "" {
				wantSource = FromInferred
			}
			if got.Placement != tt.want || got.Source != wantSource || !strings.Contains(got.Reason, tt.wantReason) {
				t.Errorf("got %+v, want %s from %s saying %q", got, tt.want, wantSource, tt.wantReason)
			}
		})
	}
}

func TestStateful_Volumes_OnlyDataCounts(t *testing.T) {
	t.Parallel()
	data := compose.Volume{Source: "data", Target: "/data"}
	cache := compose.Volume{Source: "mod", Target: "/mod", Cache: true}
	source := compose.Volume{Source: "/src", Target: "/src", Bind: true, Sync: true}
	for _, tt := range []struct {
		name string
		svc  compose.Service
		want bool
	}{
		{"data", compose.Service{Image: "acme/x", Volumes: []compose.Volume{data, cache}}, true},
		{"a cache", compose.Service{Image: "golang", Volumes: []compose.Volume{cache}}, false},
		{"mounted source with volumes", compose.Service{Image: "node", Volumes: []compose.Volume{source, data}}, false},
		{"a store mounting its scripts", compose.Service{Image: "postgres:17", Volumes: []compose.Volume{source, data}}, true},
	} {
		if got := Stateful(&tt.svc); (got != "") != tt.want {
			t.Errorf("%s: Stateful = %q, want stateful %v", tt.name, got, tt.want)
		}
	}
}

func TestUnkeptStores_DataStoresWithoutVolumes_Listed(t *testing.T) {
	t.Parallel()
	p := &compose.Project{Services: map[string]*compose.Service{
		"db":      {Name: "db", Image: "postgres:17"},
		"kept":    {Name: "kept", Image: "postgres:17", Volumes: []compose.Volume{{Source: "pgdata", Target: "/var/lib/postgresql/data"}}},
		"bound":   {Name: "bound", Image: "mysql:8", Volumes: []compose.Volume{{Source: "/srv/mysql", Target: "/var/lib/mysql", Bind: true}}},
		"initsql": {Name: "initsql", Image: "mariadb", Volumes: []compose.Volume{{Source: "/src/init.sql", Target: "/docker-entrypoint-initdb.d/init.sql", Bind: true, RO: true}}},
		"custom":  {Name: "custom", Image: "acme/thing", Database: &compose.Database{Engine: "postgres"}},
		"cache":   {Name: "cache", Image: "redis:7"},
		"api":     {Name: "api", Image: "acme/api"},
	}}
	var got []string
	for _, u := range UnkeptStores(p) {
		got = append(got, u.Service+"="+u.What)
	}
	want := []string{"cache=redis", "custom=x-displacer.database", "db=postgres", "initsql=mariadb"}
	if !slices.Equal(got, want) {
		t.Errorf("UnkeptStores = %v, want %v", got, want)
	}
	if w := (Unkept{Service: "db", What: "postgres"}).Warning(); !strings.Contains(w, "lost whenever it is recreated") {
		t.Errorf("warning doesn't say why: %q", w)
	}
}
