package dockerapi

import (
	"testing"

	"github.com/moby/moby/api/types/container"
)

func TestUsageOf_Cgroups_MemoryLessInactiveCache(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		usage uint64
		stats map[string]uint64
		want  uint64
	}{
		{"cgroup v2", 1000, map[string]uint64{"inactive_file": 300}, 700},
		{"cgroup v1", 1000, map[string]uint64{"total_inactive_file": 400}, 600},
		{"v2 wins over v1", 1000, map[string]uint64{"inactive_file": 300, "total_inactive_file": 400}, 700},
		{"no cache figure", 1000, nil, 1000},
		{"cache above usage", 100, map[string]uint64{"inactive_file": 300}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := container.StatsResponse{MemoryStats: container.MemoryStats{Usage: tt.usage, Stats: tt.stats}}
			if got := usageOf(s).Mem; got != tt.want {
				t.Errorf("Mem = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestUsageOf_Networks_Summed(t *testing.T) {
	t.Parallel()
	s := container.StatsResponse{Networks: map[string]container.NetworkStats{
		"eth0": {RxBytes: 10, TxBytes: 1},
		"eth1": {RxBytes: 5, TxBytes: 2},
	}}
	if u := usageOf(s); u.RxB != 15 || u.TxB != 3 {
		t.Errorf("RxB, TxB = %d, %d; want 15, 3", u.RxB, u.TxB)
	}
}

func TestCapped_Write_KeepsFirstMaxBytes(t *testing.T) {
	t.Parallel()
	w := &capped{max: 5}
	for _, s := range []string{"abc", "defg", "hij"} {
		if n, err := w.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", s, n, err)
		}
	}
	if got := w.String(); got != "abcde" {
		t.Errorf("kept %q, want %q", got, "abcde")
	}
}
