package cli

import (
	"os"
	"path/filepath"
	"testing"

	"displacer.sh/displacer/internal/defaults"
)

func TestAsRole_Nodes_RolesNotServers(t *testing.T) {
	t.Parallel()
	roles := defaults.Roles{"remote": "devbox", "gpu": "gpu-7"}
	tests := []struct{ node, want string }{
		{"laptop", "local"},
		{"devbox", "remote"},
		{"gpu-7", "gpu"},
		{"box", "box"},
	}
	for _, tt := range tests {
		t.Run(tt.node, func(t *testing.T) {
			if got := asRole(tt.node, "laptop", "devbox", roles); got != tt.want {
				t.Errorf("asRole(%s) = %q, want %q", tt.node, got, tt.want)
			}
		})
	}
}

func TestFirstUp_ProjectState_OffersWalkthrough(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		overlay bool
		file    bool
		state   bool
		reset   bool
		want    bool
	}{
		{name: "fresh project", want: true},
		{name: "has a file", file: true},
		{name: "was up before", state: true},
		{name: "was up before, reset", state: true, reset: true, want: true},
		{name: "a worktree", overlay: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.file {
				if err := defaults.Write(dir, &defaults.File{Services: map[string]string{"db": "remote"}}); err != nil {
					t.Fatal(err)
				}
			}
			if tt.state {
				if err := os.MkdirAll(filepath.Join(dir, ".displacer"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".displacer", "state.json"), []byte("{}"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := firstUp(tt.overlay, dir, tt.reset); got != tt.want {
				t.Errorf("firstUp = %v, want %v", got, tt.want)
			}
		})
	}
}
