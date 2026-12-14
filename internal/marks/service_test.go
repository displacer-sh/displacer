package marks

import (
	"testing"

	"displacer.sh/displacer/internal/controller"
)

func TestRepoPath_References_DropRegistryTagAndLibrary(t *testing.T) {
	cases := map[string]string{
		"postgres:17-alpine":                     "postgres",
		"docker.io/library/redis:7":              "redis",
		"ghcr.io/acme/api:1.2":                   "acme/api",
		"localhost:5000/thing":                   "thing",
		"mcr.microsoft.com/mssql/server:2022":    "mssql/server",
		"bitnami/redis@sha256:abc":               "bitnami/redis",
		"registry.local:5000/team/valkey:8-beta": "team/valkey",
		"":                                       "",
	}
	for in, want := range cases {
		if got := repoPath(in); got != want {
			t.Errorf("repoPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPickMark_Services_ImageThenBuildThenPortThenName(t *testing.T) {
	tests := []struct {
		name, svc, image string
		from             []string
		ports            []int
		build            bool
		slug, cat        string
	}{
		{"official image", "db", "postgres:17-alpine", nil, nil, false, "postgresql", "db"},
		{"vendor's repo", "db", "bitnami/postgresql:16", nil, nil, false, "postgresql", "db"},
		{"owner key", "db", "postgis/postgis:16-3.4", nil, nil, false, "postgresql", "db"},
		{"suffixed name", "cache", "redis/redis-stack:latest", nil, nil, false, "redis", "cache"},
		{"registry path", "sql", "mcr.microsoft.com/mssql/server:2022-latest", nil, nil, false, "", "db"},
		{"owner forbids its mark", "kv", "valkey/valkey:8", nil, nil, false, "", "cache"},
		{"selfh.st mark", "s3", "dxflrs/garage:v2.6.0", nil, nil, false, "garage", "storage"},
		{"exporter is not node", "metrics", "prom/node-exporter", nil, nil, false, "prometheus", "events"},
		{"multi-stage build reads the runtime", "api", "", []string{"golang:1.23", "gcr.io/distroless/static"}, []int{8080}, true, "go", "runtime"},
		{"runtime beats a later distro", "web", "", []string{"alpine:3.20", "node:22"}, nil, true, "nodedotjs", "runtime"},
		{"distro only, after port and name", "worker", "", []string{"debian:12"}, nil, true, "debian", "base"},
		{"port over a distro", "store", "", []string{"alpine"}, []int{5432}, true, "", "db"},
		{"unknown image, known port", "thing", "registry.local/thing:1", nil, []int{6379}, false, "", "cache"},
		{"own mark", "mail", "axllent/mailpit:v1.21", nil, nil, false, "mailpit", "mail"},
		{"name word", "smtp", "acme/relay", nil, nil, false, "", "mail"},
		{"build with nothing to go on", "api", "", nil, []int{8080}, true, "", "runtime"},
		{"nothing at all", "worker", "acme/worker", nil, nil, false, "", "box"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slug, cat := pickMark(tt.svc, tt.image, tt.from, tt.ports, tt.build)
			if slug != tt.slug || cat != tt.cat {
				t.Errorf("pickMark = %q, %q; want %q, %q", slug, cat, tt.slug, tt.cat)
			}
		})
	}
}

func TestMarkRules_EverySlugAndCategory_HasArtwork(t *testing.T) {
	for _, r := range markRules {
		if _, ok := brandMarks[r.slug]; !ok && r.slug != "" {
			t.Errorf("rule %q has no generated mark", r.slug)
		}
	}
	for _, c := range portCats {
		if _, ok := catTitles[c]; !ok {
			t.Errorf("port category %q has no title", c)
		}
	}
	for _, c := range nameCats {
		if _, ok := catTitles[c]; !ok {
			t.Errorf("name category %q has no title", c)
		}
	}
}

func TestMarkOf_IconSetting_OverridesWhatTheImageSays(t *testing.T) {
	tests := []struct {
		name, icon, image string
		slug, cat         string
	}{
		{"a mark", "redis", "acme/kv", "redis", ""},
		{"a category", "db", "acme/kv", "", "db"},
		{"unknown name is ignored", "nosuchthing", "postgres:17", "postgresql", "db"},
		{"none set", "", "postgres:17", "postgresql", "db"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slug, cat := Of(controller.ServiceStatus{Service: "x", Image: tt.image, Icon: tt.icon})
			if slug != tt.slug || cat != tt.cat {
				t.Errorf("Of = %q, %q; want %q, %q", slug, cat, tt.slug, tt.cat)
			}
		})
	}
}
