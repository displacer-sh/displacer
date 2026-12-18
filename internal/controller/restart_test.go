package controller

import (
	"context"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestSpecFor_Restart_SentButNotForAJob(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		restart string
		job     bool
		want    string
	}{
		{"none set", "", false, ""},
		{"no", "no", false, "no"},
		{"on-failure", "on-failure:2", false, "on-failure:2"},
		{"a job's own is never sent", "always", true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := testProject("init")
			s := p.Services["init"]
			s.Image, s.Restart = "img", tt.restart
			if tt.job {
				s.JobFor = []string{"api"}
			}
			if got := SpecFor(p, "demo-id", "init").Restart; got != tt.want {
				t.Errorf("Restart = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEngineRestart_EngineAlwaysRestarts_DroppedWithANote(t *testing.T) {
	t.Parallel()
	kube := wire.Caps{Engine: "kubernetes", Unsupported: []string{"replicas", "restart"}}
	tests := []struct {
		name    string
		caps    wire.Caps
		restart string
		want    string
		note    bool
	}{
		{"docker leaves it exited", wire.DockerCaps, "no", "no", false},
		{"kubernetes restarts it", kube, "no", "", true},
		{"kubernetes restarts on-failure too", kube, "on-failure", "", true},
		{"always anywhere", kube, "always", "always", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := New(Deps{Project: testProject("init"), Nodes: capsNodes{fakeNodes{local: "laptop"}, tt.caps}})
			got, note := c.engineRestart(context.Background(), "k3s", wire.ServiceSpec{Service: "init", Restart: tt.restart})
			if got.Restart != tt.want || (note != "") != tt.note {
				t.Fatalf("restart %q, note %q; want %q, a note: %v", got.Restart, note, tt.want, tt.note)
			}
			if tt.note && !strings.Contains(note, "restart: "+tt.restart) {
				t.Errorf("note %q doesn't name the policy", note)
			}
		})
	}
}
