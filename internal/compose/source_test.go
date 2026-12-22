package compose

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLoad_BindMounts_SourceIsSyncedAndDoesntTie(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	for _, d := range []string{"src", "data"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "rows.db"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("init", "-q")
	git("add", "src")
	git("commit", "-q", "-m", "src")
	yml := `
services:
  api:
    image: golang
    volumes: ["./src:/app"]
  worker:
    image: golang
    volumes: ["./src:/app", "./data:/data"]
  pinned:
    image: golang
    volumes: ["./src:/app"]
    x-displacer: {sync: false}
  outside:
    image: golang
    volumes: ["/etc:/host-etc:ro"]
`
	p := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(p, []byte(yml), 0o644); err != nil {
		t.Fatal(err)
	}
	proj, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		svc      string
		sources  int
		wantTied bool
	}{
		{"api", 1, false},    // its source goes with it
		{"worker", 1, true},  // data git doesn't track stays a bind mount
		{"pinned", 0, true},  // x-displacer.sync: false
		{"outside", 0, true}, // outside the project
	}
	for _, tt := range tests {
		s := proj.Services[tt.svc]
		if got := len(s.Sources()); got != tt.sources {
			t.Errorf("%s: %d synced sources, want %d", tt.svc, got, tt.sources)
		}
		if tied := s.Tied() != ""; tied != tt.wantTied {
			t.Errorf("%s: Tied() = %q, want tied %v", tt.svc, s.Tied(), tt.wantTied)
		}
	}
}

func TestLoad_BindMounts_OutsideGit_StayTied(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  api:
    image: golang
    volumes: ["./:/app"]
`)
	if s := p.Services["api"]; len(s.Sources()) != 0 || s.Tied() == "" {
		t.Errorf("a bind mount outside a git checkout: sources %v, tied %q; want none and tied", s.Sources(), s.Tied())
	}
}
