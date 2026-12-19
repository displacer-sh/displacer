package cli

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/trust"
)

func TestSealedLine_Recipients_NamedOrWarned(t *testing.T) {
	t.Parallel()
	ms := []daemon.MachineView{{MachineInfo: device.MachineInfo{Name: "pg", Key: "k-pg"}}}
	tests := []struct {
		name string
		env  trust.Env
		ms   []daemon.MachineView
		want string
	}{
		{"a machine reached", trust.Env{Name: "dev", Version: 2, Recipients: []string{"k-pg", "k-me"}}, ms, "sealed to machines pg and 1 other keys"},
		{"a tag nothing has", trust.Env{Name: "prod", Version: 1, MachineTags: []string{"env:prod"}, Recipients: []string{"k-me"}}, ms, "No machine is tagged env:prod yet"},
		{"no machines at all", trust.Env{Name: "x", Version: 1, Recipients: []string{"k-me"}}, nil, "No machine is in the team yet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sealedLine(tt.env, tt.ms)
			if !strings.Contains(got, tt.want) {
				t.Errorf("sealedLine = %q, want %q", got, tt.want)
			}
		})
	}
}
