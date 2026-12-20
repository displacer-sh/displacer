package daemon

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/wire"
)

func TestRelayWhy_Links_Reason(t *testing.T) {
	relayed := func(local, peer string) mesh.LinkInfo {
		return mesh.LinkInfo{Connected: true, Path: mesh.PathRelay, Via: "hub", PathLayer: true, LocalNAT: local, NAT: peer}
	}
	tests := []struct {
		name string
		l    mesh.LinkInfo
		want string
	}{
		{"direct", mesh.LinkInfo{Connected: true, Path: mesh.PathP2P, PathLayer: true}, ""},
		{"down", mesh.LinkInfo{}, ""},
		{"older build", mesh.LinkInfo{Connected: true, Path: mesh.PathRelay, Via: "hub"}, "older hole punching"},
		{"no STUN here", relayed(wire.NATUnknown, wire.NATEasy), "this computer got no answer"},
		{"no STUN there", relayed(wire.NATEasy, wire.NATUnknown), "box got no answer"},
		{"two hard NATs", relayed(wire.NATHard, wire.NATHard), "both ends"},
		{"still trying", relayed(wire.NATEasy, wire.NATHard), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			why, _ := relayWhy("box", tt.l)
			if (tt.want == "") != (why == "") || !strings.Contains(why, tt.want) {
				t.Fatalf("got %q, want something with %q", why, tt.want)
			}
		})
	}
}
