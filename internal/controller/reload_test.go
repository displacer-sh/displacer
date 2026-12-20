package controller

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/wire"
)

func TestDiffServices_Edits_AddedRemovedAndPorts(t *testing.T) {
	t.Parallel()
	withPort := func(p *compose.Project, svc string, port int) *compose.Project {
		p.Services[svc].Ports = []int{port}
		return p
	}
	tests := []struct {
		name     string
		old, cur *compose.Project
		want     serviceDiff
	}{
		{"same", testProject("api", "db"), testProject("api", "db"), serviceDiff{}},
		{"added", testProject("api"), testProject("api", "web"), serviceDiff{added: []string{"web"}}},
		{"removed", testProject("api", "web"), testProject("api"), serviceDiff{removed: []string{"web"}}},
		{"port changed", withPort(testProject("api"), "api", 80), withPort(testProject("api"), "api", 8080),
			serviceDiff{ports: []string{"api"}}},
		{"added and removed", testProject("api", "old"), testProject("api", "new"),
			serviceDiff{added: []string{"new"}, removed: []string{"old"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := diffServices(tt.old, tt.cur); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("diffServices = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestChangedSlots_Containers_OnlyChangedFingerprints(t *testing.T) {
	t.Parallel()
	p := plan{slots: map[string]want{
		"laptop/api": {real: true},
		"laptop/db":  {real: true},
		"laptop/web": {target: "box", proj: "demo"},
	}}
	running := map[string]bool{"laptop/api": true, "laptop/db": true}
	fps := map[string]string{"api": "c1:new", "db": "c1:db", "web": "c1:web"}
	want := func(svc string) string { return fps[svc] }
	svc := func(name, fp string) wire.ContainerState {
		return wire.ContainerState{Service: name, Role: "service", State: "running", Fingerprint: fp}
	}
	tests := []struct {
		name string
		have []wire.ContainerState
		want []string
	}{
		{"unchanged", []wire.ContainerState{svc("api", "c1:new"), svc("db", "c1:db")}, nil},
		{"one changed", []wire.ContainerState{svc("api", "c1:old"), svc("db", "c1:db")}, []string{"laptop/api"}},
		{"asleep and changed", []wire.ContainerState{{Service: "api", Role: "service", State: "asleep", Fingerprint: "c1:old"}}, []string{"laptop/api"}},
		{"no fingerprint: older agent", []wire.ContainerState{svc("api", "")}, nil},
		{"proxy ignored", []wire.ContainerState{{Service: "api", Role: "proxy", Fingerprint: "c1:old"}}, nil},
		{"team's shared server ignored", []wire.ContainerState{{Service: "db", Role: "service", Shared: "acme", Fingerprint: "c1:old"}}, nil},
		{"slot no longer real: the reconcile removes it", []wire.ContainerState{svc("web", "c1:old")}, nil},
		{"not running here", []wire.ContainerState{svc("gone", "c1:old")}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := changedSlots("laptop", p, tt.have, running, want); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("changedSlots = %q, want %q", got, tt.want)
			}
		})
	}
}

// statusNode is a recNode that reports containers carrying the
// fingerprints in fps, for the services in run, and the proxies it made.
type statusNode struct {
	*recNode
	run map[string]bool
	fps map[string]string
}

func (n *statusNode) Status(_ context.Context, project string) ([]wire.ContainerState, error) {
	var out []wire.ContainerState
	for svc := range n.run {
		out = append(out, wire.ContainerState{Service: svc, Role: "service", State: "running", Fingerprint: n.fps[project+"/"+svc]})
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for key := range n.made {
		if svc, ok := strings.CutSuffix(key, "/proxy"); ok {
			out = append(out, wire.ContainerState{Service: svc, Role: "proxy", State: "running"})
		}
	}
	return out, nil
}

type statusNodes struct{ m map[string]*statusNode }

func (f statusNodes) Local() Node                          { return f.m["laptop"] }
func (f statusNodes) Get(name string) Node                 { return f.m[name] }
func (f statusNodes) Ensure(context.Context, string) error { return nil }
func (f statusNodes) Info(name string) NodeStatus          { return NodeStatus{Name: name, Connected: true} }
func (f statusNodes) Known(name string) bool               { return f.m[name] != nil }

// reloadProject is api and db, images both, in dir.
func reloadProject(dir string, names ...string) *compose.Project {
	p := testProject(names...)
	p.Dir = dir
	p.File = dir + "/compose.yaml"
	for _, s := range p.Services {
		s.Image = "img/" + s.Name
	}
	return p
}

func TestReload_Base_StartsOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		edit      func(p *compose.Project) *compose.Project
		wantCalls []string
		want      ReloadResult
	}{
		{"unchanged", func(p *compose.Project) *compose.Project { return p }, nil, ReloadResult{}},
		{"env changed", func(p *compose.Project) *compose.Project {
			p.Services["api"].Env = []string{"MODE=new"}
			return p
		}, []string{"laptop:run api"}, ReloadResult{Restarted: []string{"api"}}},
		{"volume size changed", func(p *compose.Project) *compose.Project {
			p.Services["db"].Volumes = []compose.Volume{{Source: "data", Target: "/data", Size: 2 << 30}}
			return p
		}, []string{"laptop:run db"}, ReloadResult{Restarted: []string{"db"}}},
		{"working_dir changed", func(p *compose.Project) *compose.Project {
			p.Services["api"].Run = &wire.RunOptions{WorkingDir: "/srv"}
			return p
		}, []string{"laptop:run api"}, ReloadResult{Restarted: []string{"api"}}},
		{"service added", func(p *compose.Project) *compose.Project {
			p.Services["web"] = &compose.Service{Name: "web", Image: "img/web"}
			return p
		}, []string{"laptop:run web"}, ReloadResult{Added: []string{"web"}}},
		{"service removed", func(p *compose.Project) *compose.Project {
			delete(p.Services, "api")
			return p
		}, []string{"laptop:stop api"}, ReloadResult{Removed: []string{"api"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			log := &callLog{}
			laptop := &statusNode{recNode: &recNode{name: "laptop", log: log}, run: map[string]bool{"api": true, "db": true}, fps: map[string]string{}}
			c := New(Deps{Project: reloadProject(dir, "api", "db"), Nodes: statusNodes{map[string]*statusNode{"laptop": laptop}}})
			c.placement = map[string]string{"api": "laptop", "db": "laptop"}
			c.running = map[string]bool{"laptop/api": true, "laptop/db": true}
			c.used = map[string]bool{"laptop": true}
			for svc := range laptop.run {
				laptop.fps["demo/"+svc] = c.fingerprintOf(svc, c.runSpec(svc, "laptop"))
			}

			got, err := c.Reload(context.Background(), tt.edit(reloadProject(dir, "api", "db")), nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("result %+v, want %+v", got, tt.want)
			}
			if !reflect.DeepEqual(log.calls, tt.wantCalls) {
				t.Errorf("calls %q, want %q", log.calls, tt.wantCalls)
			}
		})
	}
}

func TestReload_Overlay_RestartsOnlyItsOwnChangedForks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		edit      func(p *compose.Project)
		wantCalls []string
		wantForks []string
	}{
		{"base's service changed in the worktree: still the base's", func(p *compose.Project) {
			p.Services["db"].Env = []string{"X=1"}
		}, nil, []string{"api"}},
		{"fork changed: it alone starts again", func(p *compose.Project) {
			p.Services["api"].Env = []string{"X=1"}
		}, []string{"laptop:run api"}, []string{"api"}},
		{"service the base lacks: the overlay runs it", func(p *compose.Project) {
			p.Services["worker"] = &compose.Service{Name: "worker", Image: "img/worker"}
		}, []string{"laptop:run worker"}, []string{"api", "worker"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := &callLog{}
			laptop := &statusNode{recNode: &recNode{name: "laptop", log: log, made: map[string]bool{"db/proxy": true}},
				run: map[string]bool{"api": true}, fps: map[string]string{}}
			nodes := statusNodes{map[string]*statusNode{"laptop": laptop}}
			base := New(Deps{Project: reloadProject(t.TempDir(), "api", "db"), Nodes: nodes})
			base.placement = map[string]string{"api": "laptop", "db": "laptop"}
			base.running = map[string]bool{"laptop/api": true, "laptop/db": true}

			dir := t.TempDir()
			o := New(Deps{Project: reloadProject(dir, "api", "db"), Base: base, Nodes: nodes,
				Identity: instance.Identity{Project: "demo", Instance: "feat"}})
			o.placement = map[string]string{"api": "laptop", "db": "laptop"}
			o.forks = map[string]bool{"api": true}
			o.running = map[string]bool{"laptop/api": true}
			o.used = map[string]bool{"laptop": true}
			dbProxy := want{target: "laptop", proj: "demo"}
			o.applied = map[string]string{"laptop/db": proxyKey(dbProxy, o.proxySpec("db", dbProxy))}
			laptop.fps[o.id+"/api"] = o.fingerprintOf("api", o.runSpec("api", "laptop"))

			p := reloadProject(dir, "api", "db")
			tt.edit(p)
			if _, err := o.Reload(context.Background(), p, nil, nil); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(log.calls, tt.wantCalls) {
				t.Errorf("calls %q, want %q", log.calls, tt.wantCalls)
			}
			if got := sortedKeys(o.forks); !reflect.DeepEqual(got, tt.wantForks) {
				t.Errorf("forks %q, want %q", got, tt.wantForks)
			}
		})
	}
}
