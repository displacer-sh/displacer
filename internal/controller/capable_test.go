package controller

import (
	"context"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/changes"
	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/wire"
)

// capNodes is fakeNodes whose server is connected and says what it can do.
type capNodes struct {
	fakeNodes
	caps  wire.Caps
	asked *int
}

type capNode struct {
	Node
	n capNodes
}

func (n capNode) Caps(context.Context) (wire.Caps, error) { *n.n.asked++; return n.n.caps, nil }

func (n capNodes) Get(name string) Node { return capNode{n.fakeNodes.Get(name), n} }
func (n capNodes) Info(name string) NodeStatus {
	return NodeStatus{Name: name, Connected: true}
}

func adviceIDs(items []AdviceItem) []string {
	var out []string
	for _, a := range items {
		out = append(out, a.ID)
	}
	return out
}

func TestAdvise_ServerCantRunIt_NotAdvised(t *testing.T) {
	t.Parallel()
	source := []compose.Volume{{Source: "/src/db", Target: "/init", Bind: true, Sync: true}}
	current := wire.DockerCaps
	current.SyncedSource = true
	for _, tt := range []struct {
		name string
		caps wire.Caps
		want []string
	}{
		{"an agent too old for synced source", wire.DockerCaps, []string{"shift:cache:devbox"}},
		{"a current agent", current, []string{"shift:cache:devbox", "shift:db:devbox"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := testProject("db", "cache")
			p.Dir = t.TempDir()
			p.Services["db"].Image, p.Services["db"].Volumes = "postgres:17", source
			p.Services["cache"].Image = "redis:7"
			asked := 0
			c := New(Deps{Project: p, Nodes: capNodes{fakeNodes{local: "laptop"}, tt.caps, &asked}})
			if err := c.loadState(); err != nil {
				t.Fatal(err)
			}
			c.remote, c.phase = "devbox", ""
			for range 2 {
				if got := adviceIDs(c.advise(t.Context(), nil)); !slices.Equal(got, tt.want) {
					t.Errorf("advice = %v, want %v", got, tt.want)
				}
			}
			if asked != 1 {
				t.Errorf("asked the server %d times, want once", asked)
			}
		})
	}
}

func TestAdvise_Worktree_OnlyWhatCanBeDone(t *testing.T) {
	t.Parallel()
	asked := 0
	nodes := capNodes{fakeNodes{local: "laptop"}, wire.DockerCaps, &asked}
	base := New(Deps{Project: testProject("api", "web"), Nodes: nodes, Remote: "devbox"})
	p := testProject("api", "web", "check") // the base has no check
	p.Services["api"].Volumes = []compose.Volume{{Source: "/src", Target: "/src", Bind: true, Sync: true}}
	o := New(Deps{Project: p, Base: base, Nodes: nodes, Remote: "devbox", Identity: instance.Identity{Project: "demo", Instance: "feat"}})
	o.forks = map[string]bool{"check": true, "web": true}
	o.placement = map[string]string{"check": "laptop", "web": "laptop"}
	o.phase = ""

	got := adviceIDs(o.adviseChanges(t.Context(), changes.Report{}))
	if !slices.Equal(got, []string{"unfork:web"}) {
		t.Errorf("advice = %v, want only unfork:web: the base has no check to go back to", got)
	}
	// The server can't keep api's source, so its fork goes here, where it runs.
	if pl, err := o.defaultPlacement(t.Context(), "api"); err != nil || pl != "laptop" {
		t.Errorf("api forks onto %q, %v; want laptop", pl, err)
	}
	if pl, err := o.defaultPlacement(t.Context(), "web"); err != nil || pl != "devbox" {
		t.Errorf("web forks onto %q, %v; want devbox", pl, err)
	}
}
