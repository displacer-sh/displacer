package cli

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/wire"
)

func TestDescribeUpdate_Outcomes_Worded(t *testing.T) {
	t.Parallel()
	older := daemon.MachineUpdate{Machine: "devbox", Outcome: wire.UpdateRefused, From: "0.2.0", Offered: "0.1.0", Reason: "older"}
	tests := []struct {
		name    string
		r       daemon.MachineUpdate
		in      daemon.MachineUpdateRequest
		ok      bool
		mention string
		hint    bool // suggests --allow-downgrade
	}{
		{"current", daemon.MachineUpdate{Machine: "devbox", Outcome: wire.UpdateCurrent, From: "0.2.0", Offered: "0.2.0"}, daemon.MachineUpdateRequest{}, true, "up to date", false},
		{"available", daemon.MachineUpdate{Machine: "devbox", Outcome: wire.UpdateAvailable, From: "0.1.0", Offered: "0.2.0"}, daemon.MachineUpdateRequest{Check: true}, true, "offers 0.2.0", false},
		{"updated", daemon.MachineUpdate{Machine: "devbox", Outcome: daemon.UpdateDone, From: "0.1.0", To: "0.2.0"}, daemon.MachineUpdateRequest{}, true, "from 0.1.0 to 0.2.0", false},
		{"rolled back", daemon.MachineUpdate{Machine: "devbox", Outcome: daemon.UpdateRolledBack, From: "0.1.0", To: "0.1.0", Offered: "0.2.0"}, daemon.MachineUpdateRequest{}, false, "rolled back", false},
		{"downgrade refused", older, daemon.MachineUpdateRequest{}, false, "older", true},
		{"downgrade refused for the version asked", older, daemon.MachineUpdateRequest{Version: "0.1.0"}, false, "older", true},
		{"downgrade refused with the flag given", older, daemon.MachineUpdateRequest{AllowDowngrade: true}, false, "older", false},
		{"another version asked for", older, daemon.MachineUpdateRequest{Version: "0.3.0"}, false, "older", false},
		{"refused for another reason", daemon.MachineUpdate{Machine: "devbox", Outcome: wire.UpdateRefused, From: "0.1.0", Offered: "0.2.0", Reason: "below the team's minimum build"}, daemon.MachineUpdateRequest{}, false, "minimum build", false},
		{"an outcome from a newer build", daemon.MachineUpdate{Machine: "devbox", Outcome: "staged"}, daemon.MachineUpdateRequest{}, false, "doesn't know", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg, ok := describeUpdate(tt.r, tt.in, "displacer machine update "+tt.r.Machine, "displacer-agent")
			if ok != tt.ok || !strings.Contains(msg, tt.mention) || strings.Contains(msg, "--allow-downgrade") != tt.hint {
				t.Fatalf("describeUpdate = %q, %v; want %v, %q, hint %v", msg, ok, tt.ok, tt.mention, tt.hint)
			}
		})
	}
}
