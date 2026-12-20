package daemon

import (
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/wire"
)

func TestRelayWhy_Links_Reason(t *testing.T) {
	now := time.Now()
	relayed := func(local, peer string) mesh.LinkInfo {
		return mesh.LinkInfo{Connected: true, Path: mesh.PathRelay, Via: "hub", PathLayer: true, PathSince: now.Add(-time.Minute),
			LocalNAT: local, NAT: peer, LocalNATKeeps: local == wire.NATEasy, NATKeeps: peer == wire.NATEasy}
	}
	fresh := relayed(wire.NATUnknown, wire.NATUnknown)
	fresh.PathSince = now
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
		{"two NATs that change ports", relayed(wire.NATUnsure, wire.NATHard), "both ends"},
		{"still checking", fresh, ""},
		{"still trying", relayed(wire.NATEasy, wire.NATHard), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			why, _ := relayWhy("box", tt.l, now)
			if (tt.want == "") != (why == "") || !strings.Contains(why, tt.want) {
				t.Fatalf("got %q, want something with %q", why, tt.want)
			}
		})
	}
}
