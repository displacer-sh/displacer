package mesh

import "displacer.sh/displacer/internal/wire"

// Path is how a session reaches the other node.
type Path string

const (
	// PathDirect is TCP straight to where the other node listens.
	PathDirect Path = "direct"
	// PathP2P is hole-punched: QUIC over the UDP path ICE found.
	PathP2P Path = "p2p"
	// PathRelay is a stream relayed by another node.
	PathRelay Path = "relay"
)

// rank orders paths best first: direct, then hole-punched, then relayed.
func (p Path) rank() int {
	switch p {
	case PathDirect:
		return 0
	case PathP2P:
		return 1
	}
	return 2
}

// Link kinds say why this node talks to the other one. A session's kind
// (tunnel.Auth.Kind) decides which streams it may open here.
const (
	// KindAgent is a team machine's agent.
	KindAgent = "agent"
	// KindHub is the hub this node joined.
	KindHub = "hub"
	// KindPeer is an agent introduced by a laptop.
	KindPeer = "peer"
	// KindController is a laptop that presented this agent's token.
	KindController = "controller"
	// KindMember is a node that presented this hub's token.
	KindMember = "member"
	// KindClient is a node a control plane doesn't know. It may call only
	// the control plane's RPCs, which check its certificate themselves.
	KindClient = "client"
	// KindSync is a team device whose certificate is newer than this
	// machine's copy of the team log (trust.ErrBehind). It may call only
	// the extra RPCs listed for it (records and envelopes), until the
	// machine has caught up and closes the session.
	KindSync = "sync"
	// KindEnroll is a node that proved a machine's one-time join code
	// ([Config.TokenAuth]). It may call only the RPCs listed for it.
	KindEnroll = "enroll"
	// KindControl is the control plane a machine connects to. It may call
	// only the RPCs listed for it (pushed records and envelopes), never the
	// runtime.
	KindControl = "control"
)

// Role is what this node is.
type Role string

const (
	// RoleLaptop is a developer's machine. It relays and hole punches.
	RoleLaptop Role = "laptop"
	// RoleAgent runs services on a server. It hole punches but doesn't
	// relay.
	RoleAgent Role = "agent"
	// RoleHub relays between nodes and answers STUN. It doesn't hole punch.
	RoleHub Role = "hub"
	// RoleControl is a control plane. It accepts any TLS client as a
	// KindClient, and doesn't relay.
	RoleControl Role = "control"
)

// rpcOnly reports a kind of node that may call only the extra RPCs listed
// for it.
func rpcOnly(kind string) bool {
	return kind == KindClient || kind == KindSync || kind == KindEnroll || kind == KindControl
}

// peerOp reports a stream op any linked node but a hub may open.
func peerOp(op string) bool { return op == wire.OpDial || op == wire.OpVolumeIn }

// dialedIn reports a kind of link that only the other node opens.
func dialedIn(kind string) bool {
	return kind == KindController || kind == KindMember || transient(kind)
}

// transient reports a kind of dialed-in link that is forgotten once its
// last session ends. A control plane, for one, keeps no link to a client
// that left.
func transient(kind string) bool {
	return kind == KindClient || kind == KindSync || kind == KindEnroll
}
