package daemon

import (
	"strings"
	"testing"
)

func TestUpdateMachine_NotAnAgent_Refused(t *testing.T) {
	d := &Daemon{nodeName: "laptop"}
	tests := []struct {
		machine, want string
	}{
		{"laptop", "this computer"},
		{"local", "this computer"},
		{"hub (hub)", "a hub"},
	}
	for _, tt := range tests {
		t.Run(tt.machine, func(t *testing.T) {
			_, err := d.UpdateMachine(t.Context(), tt.machine, MachineUpdateRequest{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("UpdateMachine = %v, want %q", err, tt.want)
			}
		})
	}
}
