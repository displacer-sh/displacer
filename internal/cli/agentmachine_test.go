package cli

import (
	"strings"
	"testing"
)

func TestCheckJoinFlags_Cases_Expected(t *testing.T) {
	t.Parallel()
	fp := strings.Repeat("ab", 32)
	tests := []struct {
		name     string
		in       agentOpts
		ok       bool
		team     string
		joinCode string
	}{
		{name: "no join", ok: true},
		{name: "team in the code", in: agentOpts{join: "t1:c0de", control: "h:7444", controlFP: fp}, ok: true, team: "t1", joinCode: "c0de"},
		{name: "team flag", in: agentOpts{join: "c0de", team: "t1", control: "h:7444", controlFP: fp}, ok: true, team: "t1", joinCode: "c0de"},
		{name: "no team", in: agentOpts{join: "c0de", control: "h:7444", controlFP: fp}},
		{name: "no fingerprint", in: agentOpts{join: "t1:c0de", control: "h:7444"}},
		{name: "hub without --hub", in: agentOpts{join: "t1:c0de", control: "hub:control", controlFP: fp}},
		{name: "hub", in: agentOpts{join: "t1:c0de", control: "hub:control", controlFP: fp, hub: "h:7600"}, ok: true, team: "t1", joinCode: "c0de"},
		{name: "control without join", in: agentOpts{control: "h:7444"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := tt.in
			err := checkJoinFlags(&o)
			if (err == nil) != tt.ok {
				t.Fatalf("err %v, want ok %v", err, tt.ok)
			}
			if tt.ok && (o.team != tt.team || o.join != tt.joinCode) {
				t.Errorf("team %q code %q", o.team, o.join)
			}
		})
	}
}
