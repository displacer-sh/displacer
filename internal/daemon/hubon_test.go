package daemon

import (
	"testing"

	"displacer.sh/displacer/internal/mesh"
)

func TestHubOn_Addresses_MachineAtTheHubsHost(t *testing.T) {
	t.Parallel()
	agents := map[string]server{
		"pg":     {Name: "pg", Addr: "hub:pg"},
		"devbox": {Name: "devbox", Addr: "192.168.1.20:7443"},
	}
	tests := []struct {
		name  string
		hub   string
		links map[string]mesh.LinkInfo
		want  string
	}{
		{"a hole-punched link reached the hub's host", "203.0.113.10:7600",
			map[string]mesh.LinkInfo{"pg": {Name: "pg", Remote: "203.0.113.10"}}, "pg"},
		{"a machine added at the hub's host", "192.168.1.20:7600", nil, "devbox"},
		{"no link reached the hub's host", "203.0.113.10:7600",
			map[string]mesh.LinkInfo{"pg": {Name: "pg", Remote: "10.0.0.5"}}, ""},
		{"a relayed link has no remote", "203.0.113.10:7600",
			map[string]mesh.LinkInfo{"pg": {Name: "pg"}}, ""},
		{"a hub address without a port", "203.0.113.10", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hubOn(tt.hub, agents, tt.links); got != tt.want {
				t.Errorf("hubOn(%q) = %q, want %q", tt.hub, got, tt.want)
			}
		})
	}
}
