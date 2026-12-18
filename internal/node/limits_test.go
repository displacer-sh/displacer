package node

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestLimitsCheck_OverACap_ErrorNamesIt(t *testing.T) {
	l := Limits{Memory: 4 << 30, NanoCPUs: 2e9, Containers: 3}
	tests := []struct {
		name     string
		u        usage
		memory   int64
		nanoCPUs int64
		added    int
		want     string // "" fits
	}{
		{"room left", usage{memory: 2 << 30, nanoCPUs: 1e9, awake: 2, containers: 2}, 1 << 30, 1e9, 1, ""},
		{"exactly full", usage{memory: 3 << 30, nanoCPUs: 1e9, awake: 2, containers: 2}, 1 << 30, 1e9, 1, ""},
		{"memory over", usage{memory: 3 << 30, awake: 2, containers: 2}, 2 << 30, 0, 1, "DISPLACER_OWNER_MEMORY"},
		{"cpus over", usage{nanoCPUs: 15e8, awake: 1, containers: 1}, 0, 1e9, 1, "DISPLACER_OWNER_CPUS"},
		{"containers full", usage{containers: 3}, 0, 0, 1, "DISPLACER_OWNER_CONTAINERS"},
		{"containers full, waking one", usage{containers: 3}, 1 << 30, 1e9, 0, ""},
		{"one bigger than the cap", usage{}, 5 << 30, 0, 1, "DISPLACER_OWNER_MEMORY"},
		{"replicas fit", usage{containers: 1}, 0, 0, 2, ""},
		{"replicas past the container cap", usage{containers: 1}, 0, 0, 3, "DISPLACER_OWNER_CONTAINERS"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := l.check("devbox", "api", tt.u, tt.memory, tt.nanoCPUs, tt.added)
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("err = %v, want none", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "api")):
				t.Errorf("err = %v, want one naming %s and api", err, tt.want)
			}
		})
	}
	if err := (Limits{}).check("devbox", "api", usage{memory: 1 << 40, containers: 1000}, 1<<40, 1e12, 1); err != nil {
		t.Errorf("no caps: %v", err)
	}
}

func TestLimitsFill_CappedWithoutLimit_GetsDefaults(t *testing.T) {
	l := Limits{Memory: 4 << 30, ServiceMemory: 1 << 30, ServiceNanoCPUs: 1e9}
	tests := []struct {
		name         string
		in           wire.ServiceSpec
		capped       bool
		memory, cpus int64
	}{
		{"names none", wire.ServiceSpec{}, true, 1 << 30, 0}, // no CPU cap: no CPU default
		{"names its own", wire.ServiceSpec{Memory: 256 << 20}, true, 256 << 20, 0},
		{"not capped", wire.ServiceSpec{}, false, 0, 0},
	}
	for _, tt := range tests {
		s := tt.in
		l.fill(&s, tt.capped)
		if s.Memory != tt.memory || s.NanoCPUs != tt.cpus {
			t.Errorf("%s: memory %d cpus %d, want %d %d", tt.name, s.Memory, s.NanoCPUs, tt.memory, tt.cpus)
		}
	}
}
