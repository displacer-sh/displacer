package daemon

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/mesh"
)

func TestExplain_Failures_ReasonAndFix(t *testing.T) {
	t.Parallel()
	lan := server{Name: "devbox", Addr: "devbox.local:7443"}
	viaHub := server{Name: "pg", Addr: "hub:pg"}
	noHost := mesh.Attempt{Addr: "devbox.local:7443", Err: "dial tcp: lookup devbox.local: no such host"}
	notOnHub := mesh.Attempt{Via: "hub", Err: "relay to devbox: node devbox is not connected"}
	tests := []struct {
		name      string
		a         server
		attempts  []mesh.Attempt
		hubJoined bool
		why, fix  string // substrings
	}{
		{"away from home, no hub joined", lan, []mesh.Attempt{noHost}, false,
			"devbox.local doesn't resolve here (an mDNS name", "displacer hub join"},
		{"away from home, machine not on the hub", lan, []mesh.Attempt{noHost, notOnHub}, true,
			"devbox isn't on the hub", "put devbox on the hub"},
		{"machine behind the hub gone", viaHub, []mesh.Attempt{{Via: "hub", Err: "relay to pg: node pg is not connected"}}, true,
			"pg isn't on the hub", "start pg's agent"},
		{"laptop not on the hub", viaHub, []mesh.Attempt{{Via: "hub", Err: "node hub is not connected"}}, true,
			"this machine isn't connected to the hub", "doctor pg"},
		{"agent stopped", lan, []mesh.Attempt{{Addr: "10.0.0.5:7443", Err: "connect: connection refused"}}, true,
			"nothing listens at 10.0.0.5:7443", "doctor devbox"},
		{"rebuilt", lan, []mesh.Attempt{{Addr: "devbox.local:7443", Err: "peer certificate changed (expected 7a49…); re-pair if this is expected"}}, true,
			"another certificate", "displacer machine rm devbox"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			why, fix := explain(tt.a, mesh.LinkInfo{Attempts: tt.attempts}, tt.hubJoined)
			if !strings.Contains(why, tt.why) || !strings.Contains(fix, tt.fix) {
				t.Errorf("why %q\nfix %q\nwant %q / %q", why, fix, tt.why, tt.fix)
			}
		})
	}
}

func TestExplain_Connected_Nothing(t *testing.T) {
	t.Parallel()
	why, fix := explain(server{Name: "devbox"}, mesh.LinkInfo{Connected: true, Attempts: []mesh.Attempt{{Err: "x"}}}, true)
	if why != "" || fix != "" {
		t.Errorf("%q %q", why, fix)
	}
}
