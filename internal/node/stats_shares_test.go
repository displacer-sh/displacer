package node

import (
	"reflect"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

func TestShares_ServicesOnly_CPUSinceLastReading(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	prev := map[string]engine.Usage{"a": {Read: t0, CPU: 0}, "b": {Read: t0, CPU: 9e9}}
	cur := map[string]engine.Usage{
		"a": {Read: t0.Add(2 * time.Second), CPU: 1e9, Mem: 100}, // half a CPU
		"b": {Read: t0.Add(time.Second), CPU: 1e8, Mem: 20},      // restarted: memory only
		"c": {Read: t0.Add(time.Second), CPU: 5e8, Mem: 30},      // first reading
		"x": {Read: t0.Add(time.Second), CPU: 5e8, Mem: 99},      // not displacer's
	}
	svc := func(p, s string) map[string]string { return map[string]string{LabelProject: p, LabelService: s} }
	labels := map[string]map[string]string{"a": svc("shop", "api"), "b": svc("shop", "db"), "c": svc("atlas", "web")}
	got := shares(prev, cur, labels)
	want := []wire.WorkloadStats{
		{Project: "atlas", Service: "web", MemUsed: 30},
		{Project: "shop", Service: "api", CPU: .5, MemUsed: 100},
		{Project: "shop", Service: "db", MemUsed: 20},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("shares = %+v, want %+v", got, want)
	}
}

func TestOwnWorkloads_Owned_OnlyTheOwnersInTheirNames(t *testing.T) {
	ws := []wire.WorkloadStats{{Project: "1a2b3c4d5e6f.shop"}, {Project: "abcdefabcdef.shop"}, {Project: "plain"}}
	tests := []struct {
		name  string
		owned bool
		owner string
		want  []string
	}{
		{"not owned: all", false, "1a2b3c4d5e6f", []string{"1a2b3c4d5e6f.shop", "abcdefabcdef.shop", "plain"}},
		{"owned: the owner's own", true, "1a2b3c4d5e6f", []string{"shop"}},
		{"owned, no owner: none", true, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &Runtime{opts: Options{Owned: tt.owned}}
			var got []string
			for _, w := range r.ownWorkloads(ws, tt.owner) {
				got = append(got, w.Project)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
