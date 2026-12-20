package daemon

import (
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/wire"
)

// relayWhy says why a connected link runs through a relay rather than
// directly, and what would let it go direct; both "" for a link that is
// direct or that no reason fits yet. It reads the NAT kinds the two ends
// of a link over the path layer found (mesh.LinkInfo.NAT and LocalNAT),
// once they have had relayWhyAfter to look.
func relayWhy(name string, l mesh.LinkInfo, now time.Time) (why, fix string) {
	if !l.Connected || l.Path != mesh.PathRelay {
		return "", ""
	}
	if l.PathLayer && now.Sub(l.PathSince) < relayWhyAfter {
		return "", ""
	}
	if !l.PathLayer {
		return "its build keeps links on the older hole punching, which can't get through every NAT",
			"update " + name + " (`displacer machine update " + name + "`)"
	}
	// A NAT that changes a socket's port can't be reached at a port the
	// other end learns: many-ports punching needs the other end's to keep it.
	hard := func(k string, keeps bool) bool { return k == wire.NATHard || k == wire.NATUnsure && !keeps }
	switch {
	case l.LocalNAT == wire.NATUnknown:
		return "this computer got no answer from the hub's STUN, so it doesn't know its public address",
			"check UDP to the hub's STUN port (3478) gets through; `displacer doctor " + name + "`"
	case l.NAT == wire.NATUnknown:
		return name + " got no answer from the hub's STUN, so it doesn't know its public address",
			"check UDP from " + name + " to the hub's STUN port (3478) gets through"
	case hard(l.NAT, l.NATKeeps) && hard(l.LocalNAT, l.LocalNATKeeps):
		return "both ends are behind NATs that change a connection's port",
			"IPv6 on both ends, or a public address on either, lets them connect directly"
	}
	return "", ""
}

// relayWhyAfter is how long a link's ends get to find out about their NATs
// before a relayed link says why it is relayed.
const relayWhyAfter = 10 * time.Second
