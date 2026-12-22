package controller

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/changes"
	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/defaults"
)

func TestLoadState_ResolutionOrder_FirstSourceWins(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		saved     string            // state.json, "" for none
		file      map[string]string // .displacer.yaml, nil for none
		compose   string            // db's x-displacer.placement
		remote    string
		roles     map[string]string
		bind      bool // db bind-mounts host paths
		want      string
		wantFrom  string
		wantEvent string // substring of an event, if any
	}{
		{name: "no file: inferred remote", remote: "devbox", want: "devbox", wantFrom: defaults.FromInferred, wantEvent: "no .displacer.yaml: inferred api local, db remote"},
		{name: "no file, no server: inferred local", want: "laptop", wantFrom: defaults.FromInferred},
		{name: "compose beats inference", compose: "local", remote: "devbox", want: "laptop", wantFrom: defaults.FromCompose},
		{name: "file beats compose", file: map[string]string{"db": "remote"}, compose: "local", remote: "devbox", want: "devbox", wantFrom: defaults.FromFile},
		{name: "file says local", file: map[string]string{"db": "local"}, remote: "devbox", want: "laptop", wantFrom: defaults.FromFile},
		{name: "a file without the service infers it", file: map[string]string{"api": "local"}, remote: "devbox", want: "devbox", wantFrom: defaults.FromInferred},
		{name: "saved state beats the file", saved: `{"placement":{"db":"laptop"}}`, file: map[string]string{"db": "remote"}, remote: "devbox", want: "laptop", wantFrom: defaults.FromFile},
		{name: "a mapped role", file: map[string]string{"db": "pg"}, roles: map[string]string{"pg": "box"}, want: "box", wantFrom: defaults.FromFile},
		{name: "a role named after a paired agent", file: map[string]string{"db": "devbox"}, want: "devbox", wantFrom: defaults.FromFile},
		{name: "an unmapped role runs here", file: map[string]string{"db": "gpu"}, want: "laptop", wantFrom: defaults.FromFile, wantEvent: "role gpu isn't mapped"},
		{name: "remote with no server runs here", file: map[string]string{"db": "remote"}, want: "laptop", wantFrom: defaults.FromFile, wantEvent: "says remote, but the team has no machine"},
		{name: "bind mounts keep it here", file: map[string]string{"db": "remote"}, remote: "devbox", bind: true, want: "laptop", wantFrom: defaults.FromFile, wantEvent: "bind-mounts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.saved != "" {
				if err := os.MkdirAll(filepath.Join(dir, ".displacer"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".displacer", "state.json"), []byte(tt.saved), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			p := testProject("api", "db")
			p.Dir = dir
			p.Services["api"].Build = &compose.Build{Context: dir}
			db := p.Services["db"]
			db.Image, db.Placement = "postgres:17", tt.compose
			if tt.bind {
				db.Volumes = []compose.Volume{{Source: "/init", Target: "/docker-entrypoint-initdb.d", Bind: true}}
			}
			var f *defaults.File
			if tt.file != nil {
				f = &defaults.File{Services: tt.file}
			}
			c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop", paired: []string{"devbox", "box"}},
				Remote: tt.remote, Defaults: f, Roles: tt.roles})
			if err := c.loadState(); err != nil {
				t.Fatal(err)
			}
			if got := c.placementOf("db"); got != tt.want {
				t.Errorf("db on %q, want %q", got, tt.want)
			}
			if got := c.origin["db"].Source; got != tt.wantFrom {
				t.Errorf("db's default from %q, want %q", got, tt.wantFrom)
			}
			if got := c.placementOf("api"); got != "laptop" {
				t.Errorf("api (a build) on %q, want laptop", got)
			}
			var msgs []string
			for _, e := range c.events {
				msgs = append(msgs, e.Message)
			}
			all := strings.Join(msgs, "\n")
			if tt.wantEvent != "" && !strings.Contains(all, tt.wantEvent) {
				t.Errorf("events %q, want one saying %q", all, tt.wantEvent)
			}
		})
	}
}

func TestLoadState_ComposeRemoteWithoutServer_Fails(t *testing.T) {
	t.Parallel()
	p := testProject("db")
	p.Dir = t.TempDir()
	p.Services["db"].Placement = compose.PlacementRemote
	c := New(Deps{Project: p, Nodes: fakeNodes{local: "laptop"}})
	if err := c.loadState(); err == nil {
		t.Fatal("x-displacer.placement: remote with no server should fail, as it always has")
	}
}

func TestOverlay_ResolutionOrder_WorktreeFileOverridesBase(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		baseFile    map[string]string // base's .displacer.yaml; nil for none
		file        map[string]string // the worktree's; nil for none
		remote      string
		bind        bool     // api bind-mounts host paths
		forks       []string // already forked
		pinned      []string
		wantFork    string // where a new fork of api goes (defaultPlacement)
		wantSuggest string // api's fork suggestion, "" for none
	}{
		{name: "no files: forks go remote", remote: "devbox", wantFork: "devbox"},
		{name: "no remote: forks stay here", wantFork: "laptop"},
		{name: "bind mounts: forks stay here", remote: "devbox", bind: true, wantFork: "laptop"},
		{name: "an unchanged copy of the base's file overrides nothing", baseFile: map[string]string{"api": "local"},
			file: map[string]string{"api": "local"}, remote: "devbox", wantFork: "devbox"},
		{name: "a changed entry overrides", baseFile: map[string]string{"api": "remote"},
			file: map[string]string{"api": "local"}, remote: "devbox", wantFork: "laptop", wantSuggest: "places it local"},
		{name: "an entry the base lacks overrides", file: map[string]string{"api": "box"},
			remote: "devbox", wantFork: "box", wantSuggest: "places it box"},
		{name: "an override can't put bind mounts on a server", file: map[string]string{"api": "remote"},
			remote: "devbox", bind: true, wantFork: "laptop", wantSuggest: "places it remote"},
		{name: "a forked service isn't suggested again", file: map[string]string{"api": "local"},
			remote: "devbox", forks: []string{"api"}, wantFork: "laptop"},
		{name: "a service pinned to the base isn't suggested", file: map[string]string{"api": "local"},
			remote: "devbox", pinned: []string{"api"}, wantFork: "laptop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nodes := fakeNodes{local: "laptop", paired: []string{"devbox", "box"}}
			file := func(m map[string]string) *defaults.File {
				if m == nil {
					return nil
				}
				return &defaults.File{Services: m}
			}
			base := New(Deps{Project: testProject("api", "db"), Nodes: nodes, Remote: tt.remote, Defaults: file(tt.baseFile)})
			p := testProject("api", "db")
			if tt.bind {
				p.Services["api"].Volumes = []compose.Volume{{Source: "/src", Target: "/app", Bind: true}}
			}
			o := New(Deps{Project: p, Base: base, Nodes: nodes, Remote: tt.remote, Defaults: file(tt.file)})
			for _, f := range tt.forks {
				o.forks[f] = true
			}
			for _, f := range tt.pinned {
				o.pinned[f] = true
			}
			got, err := o.defaultPlacement(t.Context(), "api")
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.wantFork {
				t.Errorf("a fork of api goes to %q, want %q", got, tt.wantFork)
			}
			why := o.suggest(changes.Report{}).Fork["api"]
			if tt.wantSuggest == "" && why != "" || !strings.Contains(why, tt.wantSuggest) {
				t.Errorf("api's fork suggestion %q, want %q", why, tt.wantSuggest)
			}
		})
	}
}

func TestOverlay_ServiceTheBaseLacks_SavedThenOverrideThenCompose(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		saved   string
		file    map[string]string
		compose string
		want    string
	}{
		{name: "nothing says: here", want: "laptop"},
		{name: "compose says", compose: "devbox", want: "devbox"},
		{name: "the worktree's file beats compose", file: map[string]string{"jobs": "box"}, compose: "devbox", want: "box"},
		{name: "saved beats the file", saved: `{"placement":{"jobs":"laptop"}}`, file: map[string]string{"jobs": "box"}, want: "laptop"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nodes := fakeNodes{local: "laptop", paired: []string{"devbox", "box"}}
			base := New(Deps{Project: testProject("api"), Nodes: nodes, Remote: "devbox"})
			p := testProject("api", "jobs")
			p.Dir = t.TempDir()
			p.Services["jobs"].Placement = tt.compose
			if tt.saved != "" {
				if err := os.MkdirAll(filepath.Join(p.Dir, ".displacer"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(p.Dir, ".displacer", "state.json"), []byte(tt.saved), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var f *defaults.File
			if tt.file != nil {
				f = &defaults.File{Services: tt.file}
			}
			o := New(Deps{Project: p, Base: base, Nodes: nodes, Remote: "devbox", Defaults: f})
			if err := o.loadState(); err != nil {
				t.Fatal(err)
			}
			if got := o.placementOf("jobs"); got != tt.want {
				t.Errorf("jobs on %q, want %q", got, tt.want)
			}
		})
	}
}
