package daemon

import (
	"errors"
	"testing"
)

// TestResolveControl_ThroughHubWithoutFP_Refused checks that a control
// plane reached through the hub needs its fingerprint before anything is
// asked of the hub, so a hostile hub can't answer as the control plane.
func TestResolveControl_ThroughHubWithoutFP_Refused(t *testing.T) {
	t.Parallel()
	var d Daemon
	if _, err := d.ResolveControl(t.Context(), "hub:acme-ctl", ""); !errors.Is(err, ErrNoControlFP) {
		t.Fatalf("ResolveControl = %v, want ErrNoControlFP", err)
	}
}
