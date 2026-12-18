package controller

import (
	"context"
	"slices"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

func TestSpecFor_Replicas_CountAndComposeNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		replicas int
		want     int
		aliases  []string
	}{
		{"unset", 0, 0, nil},
		{"one", 1, 0, nil},
		{"three", 3, 3, []string{"demo-worker-1", "demo-worker-2", "demo-worker-3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := testProject("worker")
			p.Services["worker"].Image, p.Services["worker"].Replicas = "img", tt.replicas
			spec := SpecFor(p, "demo-id", "worker")
			if spec.Replicas != tt.want || !slices.Equal(spec.ReplicaAliases, tt.aliases) {
				t.Errorf("spec has %d replicas named %q, want %d named %q", spec.Replicas, spec.ReplicaAliases, tt.want, tt.aliases)
			}
		})
	}
}

func TestPublished_Range_OneRoutePerReplica(t *testing.T) {
	t.Parallel()
	c := New(Deps{Project: testProject("web"), Nodes: fakeNodes{local: "laptop"}})
	s := c.proj.Services["web"]
	s.Replicas = 2
	s.Published = []compose.PortMapping{{Host: 8080, Container: 80, Replica: 1}, {Host: 8081, Container: 80, Replica: 2}, {Host: 9000, Container: 9000}}
	got := c.published("web")
	want := []string{"127.0.0.1:8080->80 (replica 1)", "127.0.0.1:8081->80 (replica 2)", "127.0.0.1:9000->9000"}
	if !slices.Equal(got, want) {
		t.Errorf("published %q, want %q", got, want)
	}
	keys := map[string]bool{}
	for _, pm := range s.Published {
		keys[routeKey("web", pm)] = true
	}
	if len(keys) != 3 {
		t.Errorf("route keys %v: want one per route", keys)
	}
}

// capsNode is a node whose engine says caps.
type capsNode struct {
	Node
	caps wire.Caps
}

func (n capsNode) Caps(context.Context) (wire.Caps, error) { return n.caps, nil }

// capsNodes gives every node but the local one caps.
type capsNodes struct {
	fakeNodes
	caps wire.Caps
}

func (f capsNodes) Get(name string) Node { return capsNode{caps: f.caps} }

func TestEngineReplicas_EngineRunsOne_DroppedWithANote(t *testing.T) {
	t.Parallel()
	kube := wire.Caps{Engine: "kubernetes", Unsupported: []string{"secrets", "replicas"}}
	tests := []struct {
		name     string
		caps     wire.Caps
		replicas int
		want     int
		note     bool
	}{
		{"docker runs them", wire.DockerCaps, 3, 3, false},
		{"kubernetes runs one", kube, 3, 0, true},
		{"one anywhere", kube, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := New(Deps{Project: testProject("worker"), Nodes: capsNodes{fakeNodes{local: "laptop"}, tt.caps}})
			spec := wire.ServiceSpec{Service: "worker", Replicas: tt.replicas, ReplicaAliases: make([]string, tt.replicas)}
			got, note := c.engineReplicas(context.Background(), "k3s", spec)
			if got.Replicas != tt.want || (note != "") != tt.note {
				t.Fatalf("replicas %d, note %q; want %d, a note: %v", got.Replicas, note, tt.want, tt.note)
			}
			if tt.note && (got.ReplicaAliases != nil || !strings.Contains(note, "deploy.replicas: 3")) {
				t.Errorf("aliases %q, note %q", got.ReplicaAliases, note)
			}
		})
	}
}
