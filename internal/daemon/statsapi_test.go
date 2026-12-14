package daemon

import (
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestStatsLast_N_KeepsNewest(t *testing.T) {
	t.Parallel()
	s := Stats{Machines: []MachineSeries{{Name: "a", Samples: []wire.MachineStats{{CPUs: 1}, {CPUs: 2}, {CPUs: 3}}}, {Name: "b"}}}
	tests := []struct {
		n    int
		want []int
	}{{0, []int{1, 2, 3}}, {2, []int{2, 3}}, {5, []int{1, 2, 3}}}
	for _, tt := range tests {
		got := s.Last(tt.n).Machines[0].Samples
		if len(got) != len(tt.want) {
			t.Fatalf("Last(%d) = %v", tt.n, got)
		}
		for i := range got {
			if got[i].CPUs != tt.want[i] {
				t.Fatalf("Last(%d) = %v", tt.n, got)
			}
		}
	}
	if len(s.Machines[0].Samples) != 3 {
		t.Fatal("Last changed its receiver")
	}
}
