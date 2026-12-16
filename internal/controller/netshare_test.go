package controller

import (
	"context"
	"reflect"
	"testing"

	"displacer.sh/displacer/internal/compose"
)

func TestReload_NetworkOf_SharerMadeAgainWithItsService(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		edit      func(p *compose.Project)
		wantCalls []string
	}{
		{"service changed: its sharer starts again after it", func(p *compose.Project) {
			p.Services["api"].Env = []string{"MODE=new"}
		}, []string{"laptop:run api", "laptop:run db"}},
		{"sharer changed: it alone", func(p *compose.Project) {
			p.Services["db"].Env = []string{"MODE=new"}
		}, []string{"laptop:run db"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			proj := func() *compose.Project {
				p := reloadProject(dir, "api", "db")
				p.Services["db"].NetworkOf, p.Services["db"].DependsOn = "api", []string{"api"}
				return p
			}
			log := &callLog{}
			laptop := &statusNode{recNode: &recNode{name: "laptop", log: log}, run: map[string]bool{"api": true, "db": true}, fps: map[string]string{}}
			c := New(Deps{Project: proj(), Nodes: statusNodes{map[string]*statusNode{"laptop": laptop}}})
			c.placement = map[string]string{"api": "laptop", "db": "laptop"}
			c.running = map[string]bool{"laptop/api": true, "laptop/db": true}
			c.used = map[string]bool{"laptop": true}
			for svc := range laptop.run {
				laptop.fps["demo/"+svc] = c.fingerprintOf(svc, c.runSpec(svc, "laptop"))
			}
			p := proj()
			tt.edit(p)
			if _, err := c.Reload(context.Background(), p, nil, nil); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(log.calls, tt.wantCalls) {
				t.Errorf("calls %q, want %q", log.calls, tt.wantCalls)
			}
		})
	}
}
