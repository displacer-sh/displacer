package wire

// A link between two nodes that both have FeatLinkQUIC runs one QUIC
// connection over a path layer (internal/pathsock). It starts on a relayed
// stream that carries QUIC's datagrams, framed, and moves to a direct UDP
// path when the two ends find one, without the connection noticing.

// PathsPreamble starts the first line of a relayed stream that carries a
// link's datagrams rather than a TLS handshake. The node it reaches tells
// the two apart by the first byte: TLS starts with a handshake record
// (0x16). The line goes on with " new ID" for a new link, or with
// " again ID MAC" to carry an existing link's datagrams again after its
// relayed stream ended, MAC being proof of the link's key (both hex).
const PathsPreamble = "DXPATHS/1"

// OpPaths is the path layer's control stream inside a link's QUIC
// connection. Each side writes PathInfo lines whenever its own changes, and
// reads the other's.
const OpPaths = "paths"

// PathInfo is what one end of a link tells the other about how it can be
// reached over UDP.
type PathInfo struct {
	// Candidates are the addresses, host:port, this end may be reached at:
	// its own, the public one its NAT gave it and any port its router
	// mapped for it.
	Candidates []PathCandidate `json:"candidates,omitempty"`
	// NAT is what this end found out about its NAT.
	NAT NATInfo `json:"nat"`
}

// PathCandidate is one address an end may be reached at.
type PathCandidate struct {
	Addr string `json:"addr"`
	// Kind is local (an interface's own address), public (what STUN saw)
	// or mapped (a port the router mapped on request).
	Kind string `json:"kind"`
}

// Candidate kinds.
const (
	CandidateLocal  = "local"
	CandidatePublic = "public"
	CandidateMapped = "mapped"
)

// NATInfo is what a node learned about the NAT in front of it from STUN.
type NATInfo struct {
	// Kind is one of the NAT kinds below.
	Kind string `json:"kind,omitempty"`
	// Public is the IPv4 address the NAT gave this node, if STUN answered.
	Public string `json:"public,omitempty"`
	// Preserves says the NAT kept this node's own port.
	Preserves bool `json:"preserves,omitempty"`
	// Answered is how many STUN destinations answered.
	Answered int `json:"answered,omitempty"`
}

// NAT kinds.
const (
	// NATUnknown: no STUN destination answered.
	NATUnknown = ""
	// NATOpen: the address STUN saw is this node's own: no NAT.
	NATOpen = "open"
	// NATUnsure: one destination answered, so whether the mapping depends
	// on the destination is unknown.
	NATUnsure = "nat"
	// NATEasy: two or more destinations saw the same port: one mapping per
	// socket.
	NATEasy = "easy"
	// NATHard: destinations saw different ports: a mapping per destination,
	// as an AWS NAT Gateway does.
	NATHard = "hard"
)
