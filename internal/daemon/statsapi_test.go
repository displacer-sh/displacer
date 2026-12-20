package daemon

import (
	"errors"
	"testing"
	"time"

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

func TestStatsRecord_OneSlowRound_ShowsNoError(t *testing.T) {
	t.Parallel()
	b := newStatsBook(2 * time.Second)
	ok := []machineSample{{s: wire.MachineStats{CPUs: 4}}}
	bad := []machineSample{{err: errors.New(`Get "http://%2Fdocker.sock/info": context deadline exceeded`)}}
	round := func(ms []machineSample) string {
		b.record(time.Now(), []string{"laptop"}, ms, nil, nil)
		return b.errs["laptop"]
	}
	if e := round(bad); e == "" {
		t.Error("a machine never sampled: its first error is hidden")
	}
	round(ok)
	for i := 1; i < statsFailsShown; i++ {
		if e := round(bad); e != "" {
			t.Fatalf("failed round %d of %d already shows %q", i, statsFailsShown, e)
		}
	}
	if e := round(bad); e == "" {
		t.Errorf("after %d failed rounds in a row no error shows", statsFailsShown)
	}
	if e := round(ok); e != "" {
		t.Errorf("a good round still shows %q", e)
	}
}
