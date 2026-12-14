package config

import (
	"errors"
	"testing"
)

func TestLoad_Provision_Checked(t *testing.T) {
	const good = "dxp1.0123456789abcdef0123456789abcdef.1797328800.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	tests := []struct {
		name, value string
		ok          bool
	}{
		{"unset", "", true},
		{"a credential", good, true},
		{"a join code instead", "Zx8abc", false},
		{"cut short", good[:40], false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(map[string]string{"DISPLACER_AGENT_PROVISION": tt.value})
			var ve ValidationError
			switch {
			case tt.ok && err != nil:
				t.Fatalf("Load: %v", err)
			case tt.ok && c.Agent.Provision != tt.value:
				t.Errorf("Provision = %q", c.Agent.Provision)
			case !tt.ok && (!errors.As(err, &ve) || ve.Var != "DISPLACER_AGENT_PROVISION"):
				t.Errorf("Load = %v, want DISPLACER_AGENT_PROVISION reported", err)
			}
		})
	}
}
