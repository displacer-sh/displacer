package node

import (
	"math"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
)

func TestRollup_Readings_RatesSinceLast(t *testing.T) {
	t0 := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	at := func(d time.Duration, cpu, mem, rx, tx uint64) engine.Usage {
		return engine.Usage{Read: t0.Add(d), CPU: cpu, Mem: mem, RxB: rx, TxB: tx}
	}
	tests := []struct {
		name            string
		prev, cur       map[string]engine.Usage
		cpus            int
		wantCPU, rx, tx float64
		wantMem         uint64
		wantContainers  int
	}{
		{name: "first reading: memory only", cur: map[string]engine.Usage{"a": at(0, 5e9, 100, 10, 10)}, cpus: 4,
			wantMem: 100, wantContainers: 1},
		{name: "one CPU busy of four", cpus: 4,
			prev:    map[string]engine.Usage{"a": at(0, 0, 0, 0, 0)},
			cur:     map[string]engine.Usage{"a": at(2*time.Second, 2e9, 50, 2000, 400)},
			wantCPU: 25, rx: 1000, tx: 200, wantMem: 50, wantContainers: 1},
		{name: "containers add up", cpus: 2,
			prev:    map[string]engine.Usage{"a": at(0, 0, 0, 0, 0), "b": at(0, 0, 0, 0, 0)},
			cur:     map[string]engine.Usage{"a": at(time.Second, 5e8, 10, 100, 0), "b": at(time.Second, 5e8, 20, 100, 0)},
			wantCPU: 50, rx: 200, wantMem: 30, wantContainers: 2},
		{name: "restarted container skipped", cpus: 1,
			prev:    map[string]engine.Usage{"a": at(0, 9e9, 0, 0, 0)},
			cur:     map[string]engine.Usage{"a": at(time.Second, 1e8, 7, 0, 0)},
			wantMem: 7, wantContainers: 1},
		{name: "never more than all of them", cpus: 1,
			prev:    map[string]engine.Usage{"a": at(0, 0, 0, 0, 0)},
			cur:     map[string]engine.Usage{"a": at(time.Second, 3e9, 0, 0, 0)},
			wantCPU: 100, wantContainers: 1},
		{name: "unknown CPU count", cpus: 0,
			prev:           map[string]engine.Usage{"a": at(0, 0, 0, 0, 0)},
			cur:            map[string]engine.Usage{"a": at(time.Second, 1e9, 0, 0, 0)},
			wantContainers: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rollup(tt.prev, tt.cur, tt.cpus)
			if math.Abs(got.CPUPercent-tt.wantCPU) > 1e-9 || got.NetRx != tt.rx || got.NetTx != tt.tx ||
				got.MemUsed != tt.wantMem || got.Containers != tt.wantContainers {
				t.Errorf("got %+v", got)
			}
		})
	}
}
