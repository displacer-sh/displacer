package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
)

func TestLoadState_SavedPlacements_UnknownNodesFallBack(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		saved      string   // state.json
		former     []string // names this machine ran as before
		want       map[string]string
		wantWas    string // the need on api: where it ran before
		wantEvents int
	}{
		{
			name:  "known nodes are restored",
			saved: `{"placement":{"api":"devbox","db":"laptop"}}`,
			want:  map[string]string{"api": "devbox", "db": "laptop"},
		},
		{
			name:       "this machine under an old name and an unpaired agent fall back",
			saved:      `{"placement":{"api":"old-laptop","db":"box"}}`,
			want:       map[string]string{"api": "laptop", "db": "devbox"},
			wantEvents: 2,
		},
		{
			name:    "this machine under a former name is this machine",
			saved:   `{"placement":{"api":"old-laptop","db":"older"},"needs":{"api":{"intent":"edit","was":"old-laptop"}}}`,
			former:  []string{"old-laptop", "older"},
			want:    map[string]string{"api": "laptop", "db": "laptop"},
			wantWas: "laptop",
		},
		{
			name:  "aliases resolve",
			saved: `{"placement":{"api":"remote","db":"local"}}`,
			want:  map[string]string{"api": "devbox", "db": "laptop"},
		},
		{
			name:  "unreadable state keeps the compose file's",
			saved: `{`,
			want:  map[string]string{"api": "laptop", "db": "devbox"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, ".displacer"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ".displacer", "state.json"), []byte(tt.saved), 0o644); err != nil {
				t.Fatal(err)
			}
			p := testProject("api", "db")
			p.Dir = dir
			p.Services["db"].Placement = compose.PlacementRemote
			c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop", paired: []string{"devbox"}}, Remote: "devbox", Former: tt.former})
			if err := c.loadState(); err != nil {
				t.Fatal(err)
			}
			for svc, want := range tt.want {
				if got := c.placementOf(svc); got != want {
					t.Errorf("%s on %q, want %q", svc, got, want)
				}
			}
			if got := c.needs["api"].Was; got != tt.wantWas {
				t.Errorf("api's need was on %q, want %q", got, tt.wantWas)
			}
			var n int
			for _, e := range c.events {
				if strings.Contains(e.Message, "saved placement") {
					n++
				}
			}
			if n != tt.wantEvents {
				t.Errorf("%d fallback events, want %d: %v", n, tt.wantEvents, c.events)
			}
		})
	}
}

func TestResolve_RemoteMeansNothing_SaysWhy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, noRemote, want string
	}{
		{"several agents", "several paired agents (devbox, pg); set x-displacer.remote or --remote", "several paired agents (devbox, pg)"},
		{"no reason known", "", "needs a team machine"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := New(Deps{Project: testProject("api"), Nodes: fakeNodes{local: "laptop"}, NoRemote: tt.noRemote})
			_, err := c.resolve(compose.PlacementRemote)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to say %q", err, tt.want)
			}
			if got, err := c.resolve("devbox"); err != nil || got != "devbox" {
				t.Fatalf("a named node resolves without a remote: %q, %v", got, err)
			}
		})
	}
}
