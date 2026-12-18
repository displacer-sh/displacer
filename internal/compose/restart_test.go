package compose

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad_Restart_KeptAsComposeSaysIt(t *testing.T) {
	t.Parallel()
	p := load(t, `
services:
  unset: {image: x}
  stopped: {image: x, restart: unless-stopped}
  always: {image: x, restart: always}
  init: {image: x, restart: "no"}
  retry: {image: x, restart: "on-failure:3"}
  migrate: {image: x, restart: "no"}
  app:
    image: x
    depends_on:
      migrate: {condition: service_completed_successfully}
`)
	tests := []struct {
		svc      string
		want     string
		runsOnce bool
	}{
		{"unset", "", false},
		{"stopped", "", false},
		{"always", "always", false},
		{"init", "no", true},
		{"retry", "on-failure:3", true},
		{"migrate", "no", true},
		{"app", "", false},
	}
	for _, tt := range tests {
		s := p.Services[tt.svc]
		if s.Restart != tt.want || s.RunsOnce() != tt.runsOnce {
			t.Errorf("%s: restart %q, runs once %v; want %q, %v", tt.svc, s.Restart, s.RunsOnce(), tt.want, tt.runsOnce)
		}
		for _, w := range s.Warnings {
			if strings.Contains(w, "restart") {
				t.Errorf("%s: warned %q: restart is applied", tt.svc, w)
			}
		}
	}
}

func TestLoad_RestartUnknown_Refused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(f, []byte("services:\n  a: {image: x, restart: sometimes}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(f); err == nil || !strings.Contains(err.Error(), `restart "sometimes"`) {
		t.Fatalf("Load = %v, want restart refused", err)
	}
}
