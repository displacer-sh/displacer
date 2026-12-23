package changes

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/compose"
)

func TestCopied_Dockerfiles_NarrowOrWhole(t *testing.T) {
	t.Parallel()
	const api, other = "src/api/main.go", "src/web/main.go"
	tests := []struct {
		name, dockerfile string
		build            compose.Build
		yes, no          []string
	}{
		{"own folder", "FROM a\nCOPY ./src/api/ ./\n", compose.Build{}, []string{api, "src/api/deep/x"}, []string{other, "src/api2/x", "README.md"}},
		{"several sources, leading slash", "FROM a\nCOPY /src/api /pb/ /x/\n", compose.Build{}, []string{api, "pb/a.proto"}, []string{other}},
		{"JSON form", `FROM a` + "\n" + `COPY ["/src/api/", "API/"]`, compose.Build{}, []string{api}, []string{other, "API/x"}},
		{"whole context", "FROM a\nCOPY . .\n", compose.Build{}, []string{api, other}, nil},
		{"climbs to the top", "FROM a\nCOPY src/../ .\n", compose.Build{}, []string{api, other}, nil},
		{"wildcard at the top", "FROM a\nCOPY package*.json ./\nCOPY src/api .\n", compose.Build{}, []string{"package.json", "package-lock.json", api}, []string{other, "web/package.json"}},
		{"wildcard folder", "FROM a\nCOPY src/a* .\n", compose.Build{}, []string{api}, []string{other}},
		{"double star", "FROM a\nCOPY --parents src/api/**/go.mod .\n", compose.Build{}, []string{api}, []string{other}},
		{"variable file name", "FROM a\nARG E=dev\nCOPY src/api/${E}.toml .\n", compose.Build{}, []string{"src/api/dev.toml"}, []string{other}},
		{"variable folder", "FROM a\nARG D\nCOPY ${D} .\n", compose.Build{}, []string{api, other}, nil},
		{"variable that climbs", "FROM a\nARG D\nCOPY src/api/$D .\n", compose.Build{Args: map[string]string{"D": "../web"}}, []string{api, other}, nil},
		{"heredoc and download", "FROM a\nCOPY <<EOF /x\nsrc/web\nEOF\nADD https://example.com/src/web /y\nCOPY src/api .\n", compose.Build{}, []string{api}, []string{other}},
		{"copies nothing, at the top", "FROM a\nRUN echo hi\n", compose.Build{}, []string{api, other}, nil},
		{"onbuild base image", "FROM node:20-onbuild\n", compose.Build{}, []string{api, other}, nil},
		{"onbuild instruction", "FROM a\nONBUILD COPY src/api .\n", compose.Build{}, []string{api}, []string{other}},
		{"bind mount of the context", "FROM a\nRUN --mount=type=bind,target=/s make\n", compose.Build{}, []string{api, other}, nil},
		{"bind mount without a type", "FROM a\nRUN --mount=target=/s,source=src/api make\n", compose.Build{}, []string{api}, []string{other}},
		{"cache mount", "FROM a\nRUN --mount=type=cache,target=/s make\nCOPY src/api .\n", compose.Build{}, []string{api}, []string{other}},
		{"target skips other stages", "FROM a AS web\nCOPY src/web .\nFROM a AS api\nCOPY src/api .\nFROM api AS last\n", compose.Build{Target: "API"}, []string{api}, []string{other}},
		{"last stage by default", "FROM a AS web\nCOPY src/web .\nFROM a\nCOPY src/api .\n", compose.Build{}, []string{api}, []string{other}},
		{"stage copied from", "FROM a AS b\nCOPY src/api .\nFROM a\nCOPY --from=b /x /src/web/\n", compose.Build{}, []string{api}, []string{other}},
		{"stage copied from by number", "FROM a\nCOPY src/api .\nFROM a\nCOPY --from=0 /x /y\n", compose.Build{}, []string{api}, []string{other}},
		{"stage mounted from", "FROM a AS b\nCOPY src/api .\nFROM a\nRUN --mount=from=b,target=/x make\n", compose.Build{}, []string{api}, []string{other}},
		{"image tag variable", "ARG V=1\nFROM a:${V} AS web\nCOPY src/web .\nFROM a:${V:-2}\nCOPY src/api .\n", compose.Build{}, []string{api}, []string{other}},
		{"stage name variable: every stage", "ARG B=web\nFROM a AS web\nCOPY src/web .\nFROM ${B}\nCOPY src/api .\n", compose.Build{}, []string{api, other}, []string{"docs/x"}},
		{"no such target", "FROM a\nCOPY src/api .\n", compose.Build{Target: "nope"}, []string{api, other}, nil},
		{"docker's own frontend", "# syntax=docker/dockerfile:1\nFROM a\nCOPY src/api .\n", compose.Build{}, []string{api}, []string{other}},
		{"another frontend", "# syntax=example.com/mine\nFROM a\nCOPY src/api .\n", compose.Build{}, []string{api, other}, nil},
		{"not a Dockerfile", "\n", compose.Build{}, []string{api, other}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			df := filepath.Join(dir, "Dockerfile")
			write(t, df, tt.dockerfile)
			s := copied(&tt.build, dir, df)
			for _, p := range tt.yes {
				if !s.has(p) {
					t.Errorf("%s isn't seen as copied: %+v", p, s)
				}
			}
			for _, p := range tt.no {
				if s.has(p) {
					t.Errorf("%s is seen as copied: %+v", p, s)
				}
			}
		})
	}
}

func TestCopied_NothingCopied_ItsOwnFolder(t *testing.T) {
	t.Parallel()
	dir := realpath(t.TempDir())
	df := filepath.Join(dir, "src", "search", "Dockerfile")
	write(t, df, "FROM search:3\nRUN install-plugin x\n")
	s := copied(&compose.Build{}, dir, df)
	if !s.has("src/search/x.yml") || s.has("src/api/main.go") {
		t.Errorf("sources = %+v", s)
	}
}

func TestCopied_MissingDockerfile_Whole(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if s := copied(&compose.Build{}, dir, filepath.Join(dir, "Dockerfile")); !s.has("x") {
		t.Error("a missing Dockerfile hid a change")
	}
}

func TestCopied_SymlinkedSource_FollowsIt(t *testing.T) {
	t.Parallel()
	dir := realpath(t.TempDir())
	write(t, filepath.Join(dir, "lib", "shared", "a.go"), "package a\n")
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../lib/shared", filepath.Join(dir, "src", "shared")); err != nil {
		t.Fatal(err)
	}
	df := filepath.Join(dir, "Dockerfile")
	write(t, df, "FROM a\nCOPY src/shared ./\n")
	s := copied(&compose.Build{}, dir, df)
	if !s.has("lib/shared/a.go") || s.has("lib/other/a.go") {
		t.Errorf("sources = %+v", s)
	}
}

// A host path is the same mount from checkouts at different depths, and a
// project's own path is the same from each checkout.
func TestSameDefinition_Binds_HostAndProjectPaths(t *testing.T) {
	t.Parallel()
	svc := func(sources ...string) *compose.Service {
		s := &compose.Service{}
		for _, src := range sources {
			s.Volumes = append(s.Volumes, compose.Volume{Source: src, Target: "/x", Bind: true})
		}
		return s
	}
	const a, b = "/code/app", "/code/worktrees/feat/app"
	tests := []struct {
		name   string
		wt, bs *compose.Service
		want   bool
	}{
		{"host paths", svc("/var/run/docker.sock", "/"), svc("/var/run/docker.sock", "/"), true},
		{"project paths", svc(b+"/conf", b+"/../lib"), svc(a+"/conf", a+"/../lib"), true},
		{"another host path", svc("/etc/a"), svc("/etc/b"), false},
		{"one more mount", svc("/etc/a", "/etc/b"), svc("/etc/a"), false},
	}
	for _, tt := range tests {
		if got := sameDefinition(tt.wt, b, tt.bs, a); got != tt.want {
			t.Errorf("%s: same = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Services built from the top of one repository are told apart by what
// their Dockerfiles copy.
func TestDetect_SharedContext_OnlyWhatEachCopies(t *testing.T) {
	t.Parallel()
	const yaml = `name: demo
services:
  web: {build: {context: ., dockerfile: web/Dockerfile}}
  api: {build: {context: ., dockerfile: api/Dockerfile}}
  all: {build: {context: ., dockerfile: all.Dockerfile}}
`
	tests := []struct {
		name, file string
		want       []string
	}{
		{"one service's code", "web/main.go", []string{"all", "web"}},
		{"code both copy", "pb/x.proto", []string{"all", "api", "web"}},
		{"nobody's but the whole copy's", "docs/x.txt", []string{"all"}},
		{"a Dockerfile", "api/Dockerfile", []string{"all", "api"}},
		{"the ignore file", ".dockerignore", []string{"all", "api", "web"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			mainDir, wt := filepath.Join(root, "main"), filepath.Join(root, "wt")
			write(t, filepath.Join(mainDir, "compose.yaml"), yaml)
			write(t, filepath.Join(mainDir, "web", "Dockerfile"), "FROM scratch\nCOPY web pb /\n")
			write(t, filepath.Join(mainDir, "api", "Dockerfile"), "FROM scratch\nCOPY ./api/ /\nCOPY pb/ /pb\n")
			write(t, filepath.Join(mainDir, "all.Dockerfile"), "FROM scratch\nCOPY . /\n")
			run(t, mainDir, "git", "init", "-q", "-b", "main")
			run(t, mainDir, "git", "add", ".")
			run(t, mainDir, "git", "commit", "-qm", "init")
			run(t, mainDir, "git", "worktree", "add", "-q", "-b", "feat", wt)
			body := "x\n"
			if filepath.Base(tt.file) == "Dockerfile" {
				body = "FROM scratch\nCOPY api /\n"
			}
			write(t, filepath.Join(wt, filepath.FromSlash(tt.file)), body)
			r, err := Detect(t.Context(), load(t, wt), load(t, mainDir))
			if err != nil {
				t.Fatal(err)
			}
			if got := r.Changed(); !slices.Equal(got, tt.want) {
				t.Errorf("changed = %v, want %v", got, tt.want)
			}
		})
	}
}
