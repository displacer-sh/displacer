package trust

import (
	"errors"
	"strings"
	"testing"
)

// TestMachineRemove_KeyAndTLSRetired removes a machine, then tries to
// enroll its key or its TLS certificate again, under any job. A removed
// machine's identity never comes back, as a revoked device's doesn't.
func TestMachineRemove_KeyAndTLSRetired(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		rec  func(f *fixture) (string, any)
	}{
		{"its key as a machine", func(f *fixture) (string, any) {
			return KindMachineAdd, MachineAddBody{Name: "devbox2", Key: f.mach.Public(), TLS: fp("new-tls")}
		}},
		{"its TLS as a machine", func(f *fixture) (string, any) {
			return KindMachineAdd, MachineAddBody{Name: "devbox2", Key: mustKey(f.t).Public(), TLS: fp("devbox")}
		}},
		{"the same name, key and TLS", func(f *fixture) (string, any) {
			return KindMachineAdd, MachineAddBody{Name: "devbox", Key: f.mach.Public(), TLS: fp("devbox")}
		}},
		{"its key as a device", func(f *fixture) (string, any) {
			return KindDeviceAdd, DeviceAddBody{ID: "0123456789abcdef0123456789abcdef", Person: f.member, Key: f.mach.Public(), TLS: fp("new-tls"), Name: "x"}
		}},
		{"its TLS as a device", func(f *fixture) (string, any) {
			return KindDeviceAdd, DeviceAddBody{ID: "0123456789abcdef0123456789abcdef", Person: f.member, Key: mustKey(f.t).Public(), TLS: fp("devbox"), Name: "x"}
		}},
		{"its key as a control key", func(f *fixture) (string, any) {
			return KindControlKey, ControlKeyBody{Key: f.mach.Public()}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.apply(f.admin, KindMachineRemove, MachineRemoveBody{Name: "devbox"})
			kind, body := tt.rec(f)
			if err := f.try(f.admin, kind, body); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "in use") {
				t.Fatalf("%s after machine.remove = %v, want refused", kind, err)
			}
		})
	}
}
