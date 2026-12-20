package controller

import (
	"context"
	"slices"
	"testing"
)

func TestReconcile_RemovedByHand_MakesThemAgain(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		laptop   []string // what's still there
		box      []string
		team     bool // db is the team's service
		want     []string
		dontWant []string
	}{
		{name: "nothing removed", laptop: []string{"api/service", "db/proxy"}, box: []string{"db/service", "api/proxy"},
			dontWant: []string{"laptop:proxy db->box hold=false", "laptop:run api", "box:run db", "box:proxy api->laptop hold=false"}},
		{name: "proxy removed", laptop: []string{"api/service"}, box: []string{"db/service", "api/proxy"},
			want: []string{"laptop:proxy db->box hold=false"}, dontWant: []string{"laptop:run api", "box:run db"}},
		{name: "service removed", laptop: []string{"api/service", "db/proxy"}, box: []string{"api/proxy"},
			want: []string{"box:run db"}, dontWant: []string{"laptop:run api"}},
		{name: "team service: someone else's", laptop: []string{"api/service", "db/proxy"}, box: []string{"api/proxy"}, team: true,
			dontWant: []string{"box:run db"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			log := &callLog{}
			set := func(keys []string) map[string]bool {
				m := map[string]bool{}
				for _, k := range keys {
					m[k] = true
				}
				return m
			}
			nodes := map[string]*recNode{
				"laptop": {name: "laptop", log: log, made: set(tt.laptop)},
				"box":    {name: "box", log: log, made: set(tt.box)},
			}
			p := testProject("api", "db")
			p.Dir = t.TempDir()
			c := New(Deps{Project: p, Nodes: recNodes{nodes}})
			c.placement = map[string]string{"api": "laptop", "db": "box"}
			c.running = map[string]bool{"laptop/api": true, "box/db": true}
			c.used = map[string]bool{"laptop": true, "box": true}
			for sl, w := range c.plan().slots {
				if w.proxied() {
					_, svc := splitSlot(sl)
					c.applied[sl] = proxyKey(w, c.proxySpec(svc, w))
				}
			}
			if tt.team {
				c.teamSvcs = map[string]bool{"db": true}
			}
			c.placeMu.Lock()
			err := c.reconcile(context.Background())
			c.placeMu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tt.want {
				if !slices.Contains(log.calls, w) {
					t.Errorf("calls %q lack %q", log.calls, w)
				}
			}
			for _, w := range tt.dontWant {
				if slices.Contains(log.calls, w) {
					t.Errorf("calls %q have %q", log.calls, w)
				}
			}
		})
	}
}
