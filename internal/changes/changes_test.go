package changes

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"displacer.sh/displacer/internal/compose"
)

const composeYAML = `name: demo
services:
  web:
    build: ./web
    depends_on: [api]
    ports: ["8080:8080"]
  api:
    build: ./api
    depends_on: [db]
  worker:
    build: ./api
    depends_on: [db]
  db:
    image: postgres:17
`

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// repo makes a main checkout and a worktree of it, both at the same commit.
func repo(t *testing.T) (mainDir, wtDir string) {
	t.Helper()
	root := t.TempDir()
	mainDir, wtDir = filepath.Join(root, "main"), filepath.Join(root, "wt")
	write(t, filepath.Join(mainDir, "compose.yaml"), composeYAML)
	for _, svc := range []string{"web", "api"} {
		write(t, filepath.Join(mainDir, svc, "Dockerfile"), "FROM scratch\n")
		write(t, filepath.Join(mainDir, svc, "main.go"), "package main\n")
	}
	write(t, filepath.Join(mainDir, "api", ".dockerignore"), "*.md\n")
	write(t, filepath.Join(mainDir, ".gitignore"), "*.log\n")
	run(t, mainDir, "git", "init", "-q", "-b", "main")
	run(t, mainDir, "git", "add", ".")
	run(t, mainDir, "git", "commit", "-qm", "init")
	run(t, mainDir, "git", "worktree", "add", "-q", "-b", "feat", wtDir)
	return mainDir, wtDir
}

func load(t *testing.T, dir string) *compose.Project {
	t.Helper()
	p, err := compose.Load(filepath.Join(dir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDetect_Edits_MapToServices(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		edit func(t *testing.T, wt string)
		want map[string][]string
	}{
		{"fresh worktree: nothing", func(*testing.T, string) {}, map[string][]string{}},
		{"unstaged edit in a build context", func(t *testing.T, wt string) {
			write(t, filepath.Join(wt, "api", "main.go"), "package main // changed\n")
		}, map[string][]string{"api": {"api/main.go"}, "worker": {"api/main.go"}}},
		{"committed edit", func(t *testing.T, wt string) {
			write(t, filepath.Join(wt, "web", "main.go"), "package main // changed\n")
			run(t, wt, "git", "commit", "-qam", "web")
		}, map[string][]string{"web": {"web/main.go"}}},
		{"untracked file, dockerignored file and gitignored file", func(t *testing.T, wt string) {
			write(t, filepath.Join(wt, "web", "new.go"), "package main\n")
			write(t, filepath.Join(wt, "api", "NOTES.md"), "notes\n")
			write(t, filepath.Join(wt, "web", "debug.log"), "x\n")
		}, map[string][]string{"web": {"web/new.go"}}},
		{"compose definition of an image-only service", func(t *testing.T, wt string) {
			write(t, filepath.Join(wt, "compose.yaml"), composeYAML+"    environment: {X: y}\n")
		}, map[string][]string{"db": {"compose.yaml"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mainDir, wt := repo(t)
			tt.edit(t, wt)
			r, err := Detect(t.Context(), load(t, wt), load(t, mainDir))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(r.Inputs, tt.want) {
				t.Errorf("inputs = %v, want %v", r.Inputs, tt.want)
			}
		})
	}
}

func TestFingerprint_EditAgain_Changes(t *testing.T) {
	t.Parallel()
	mainDir, wt := repo(t)
	f := filepath.Join(wt, "api", "main.go")
	write(t, f, "package main // one\n")
	r1, err := Detect(t.Context(), load(t, wt), load(t, mainDir))
	if err != nil {
		t.Fatal(err)
	}
	write(t, f, "package main // two, longer\n")
	r2, err := Detect(t.Context(), load(t, wt), load(t, mainDir))
	if err != nil {
		t.Fatal(err)
	}
	if r1.Fingerprint("api") == r2.Fingerprint("api") {
		t.Error("fingerprint did not change after a second edit")
	}
	r3, err := Detect(t.Context(), load(t, wt), load(t, mainDir))
	if err != nil {
		t.Fatal(err)
	}
	if r2.Fingerprint("api") != r3.Fingerprint("api") {
		t.Error("fingerprint changed with no edit")
	}
}

func TestCallers_Graph_ReverseClosure(t *testing.T) {
	t.Parallel()
	p := &compose.Project{Services: map[string]*compose.Service{
		"web":    {Name: "web", DependsOn: []string{"api"}},
		"api":    {Name: "api", DependsOn: []string{"db", "cache"}},
		"worker": {Name: "worker", DependsOn: []string{"db"}},
		"db":     {Name: "db"},
		"cache":  {Name: "cache"},
	}}
	tests := []struct {
		changed, want []string
	}{
		{[]string{"db"}, []string{"api", "web", "worker"}},
		{[]string{"cache"}, []string{"api", "web"}},
		{[]string{"web"}, nil},
		{[]string{"api", "web"}, nil},
	}
	for _, tt := range tests {
		if got := Callers(p, tt.changed); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Callers(%v) = %v, want %v", tt.changed, got, tt.want)
		}
	}
}

func TestNumstat_TextAndBinary_TotalsLines(t *testing.T) {
	t.Parallel()
	paths, a, d := numstat("10\t2\tsrc/a.go\x00-\t-\tlogo.png\x003\t0\tREADME.md\x00")
	if a != 13 || d != 2 {
		t.Errorf("numstat = +%d -%d, want +13 -2", a, d)
	}
	if want := []string{filepath.FromSlash("src/a.go"), "logo.png", "README.md"}; !reflect.DeepEqual(paths, want) {
		t.Errorf("numstat paths = %v, want %v", paths, want)
	}
}

func TestTouched_ChangedFile_IsItsTime(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	last := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	write(t, filepath.Join(dir, "a.go"), "x\n")
	later := last.Add(48 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "a.go"), later, later); err != nil {
		t.Fatal(err)
	}
	if got := touched(dir, nil, last); !got.Equal(last) {
		t.Errorf("no paths: touched = %v, want %v", got, last)
	}
	if got := touched(dir, []string{"a.go", "gone.go"}, last); !got.Equal(later) {
		t.Errorf("touched = %v, want %v", got, later)
	}
}

func TestDetector_CommitsAndEdits_SeenAcrossCalls(t *testing.T) {
	t.Parallel()
	mainDir, wt := repo(t)
	var d Detector
	detect := func() Report {
		t.Helper()
		r, err := d.Detect(t.Context(), load(t, wt), load(t, mainDir))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := detect(); r.Stat.Ahead != 0 || len(r.Changed()) != 0 {
		t.Fatalf("fresh worktree: ahead %d, changed %v", r.Stat.Ahead, r.Changed())
	}
	write(t, filepath.Join(wt, "web", "main.go"), "package main // edited\n")
	if r := detect(); !reflect.DeepEqual(r.Changed(), []string{"web"}) || r.Stat.Added != 1 || r.Stat.Deleted != 1 {
		t.Fatalf("after an edit: changed %v, +%d -%d", r.Changed(), r.Stat.Added, r.Stat.Deleted)
	}
	run(t, wt, "git", "commit", "-qam", "edit web")
	write(t, filepath.Join(wt, "api", "new.go"), "package main\n")
	r := detect()
	if r.Stat.Ahead != 1 || r.Stat.LastCommit.IsZero() {
		t.Errorf("after a commit: ahead %d, last commit %v", r.Stat.Ahead, r.Stat.LastCommit)
	}
	if want := []string{"api", "web", "worker"}; !reflect.DeepEqual(r.Changed(), want) {
		t.Errorf("after a commit and a new file: changed %v, want %v", r.Changed(), want)
	}
	run(t, mainDir, "git", "merge", "-q", "feat")
	if r := detect(); r.Stat.Ahead != 0 || !reflect.DeepEqual(r.Changed(), []string{"api", "worker"}) {
		t.Errorf("after the base merged it: ahead %d, changed %v", r.Stat.Ahead, r.Changed())
	}
}
