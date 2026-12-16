package wire

import (
	"reflect"
	"testing"
	"time"
)

func TestRunOptions_Names_SetAttributesInOrder(t *testing.T) {
	t.Parallel()
	off := false
	for _, tc := range []struct {
		name string
		o    *RunOptions
		want []string
		host []string
	}{
		{"nil", nil, nil, nil},
		{"empty", &RunOptions{}, nil, nil},
		{"missing pull is the default", &RunOptions{PullPolicy: PullMissing}, nil, nil},
		{"init false is still set", &RunOptions{Init: &off}, []string{"init"}, nil},
		{"several", &RunOptions{Hostname: "h", WorkingDir: "/w", StopGracePeriod: time.Second, CapAdd: []string{"NET_ADMIN"}},
			[]string{"working_dir", "cap_add", "stop_grace_period", "hostname"}, []string{"cap_add"}},
		{"host reaching", &RunOptions{Privileged: true, Devices: []string{"/dev/fuse"}, SecurityOpt: []string{"seccomp=unconfined"}},
			[]string{"privileged", "devices", "security_opt"}, []string{"privileged", "devices", "security_opt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.o.Names(); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Names = %v, want %v", got, tc.want)
			}
			if got := tc.o.HostReaching(); !reflect.DeepEqual(got, tc.host) {
				t.Errorf("HostReaching = %v, want %v", got, tc.host)
			}
		})
	}
}
