package config

import (
	"errors"
	"slices"
	"testing"
)

func TestLoad_AgentAdvertise_Table_ParsesOrRejects(t *testing.T) {
	tests := []struct {
		value string
		want  []string
		bad   bool
	}{
		{"", nil, false},
		{"studio.local", []string{"studio.local"}, false},
		{"studio.local,192.168.5.1:8443,[fd00::1]:7443,fd00::2", []string{"studio.local", "192.168.5.1:8443", "[fd00::1]:7443", "fd00::2"}, false},
		{"https://studio.local", nil, true},
		{"studio.local:http", nil, true},
		{"studio.local:0", nil, true},
		{":7443", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			c, err := Load(map[string]string{"DISPLACER_AGENT_ADVERTISE": tt.value})
			var ve ValidationError
			if tt.bad {
				if !errors.As(err, &ve) || ve.Var != "DISPLACER_AGENT_ADVERTISE" {
					t.Fatalf("err = %v, want a DISPLACER_AGENT_ADVERTISE problem", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(c.Agent.Advertise, tt.want) {
				t.Errorf("Advertise = %q, want %q", c.Agent.Advertise, tt.want)
			}
		})
	}
}
