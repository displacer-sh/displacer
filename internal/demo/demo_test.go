package demo

import (
	"testing"
)

func TestWorld_Totals_AsTheMocks(t *testing.T) {
	d, err := New(Default)
	if err != nil {
		t.Fatal(err)
	}
	ct := d.containers()
	sum := 0
	for _, n := range ct {
		sum += n
	}
	active, total := 0, 0
	for _, p := range projects {
		active += p.active
		total += p.total
	}
	tests := []struct {
		name      string
		got, want int
	}{
		{"projects", len(projects), 20},
		{"containers", sum, 90},
		{"hetzner-1", ct["hetzner-1"], 41},
		{"worktrees active", active, 25},
		{"worktrees", total, 47},
		{"own copies", len(forks), 12},
		{"agents", len(d.Info().CodingAgents), 5},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: %d, want %d", tt.name, tt.got, tt.want)
		}
	}
}

func TestNew_UnknownScenario_Errors(t *testing.T) {
	if _, err := New("sideways"); err == nil {
		t.Error("no error")
	}
}
