package mesh

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// LinkSpec says how to reach a node.
type LinkSpec struct {
	Name string
	Kind string
	// Fingerprint is the node's pinned certificate.
	Fingerprint string
	// Token is presented when connecting to the node.
	Token string
	// Addrs are where the node listens, if anywhere.
	Addrs []string
	// Relays are the nodes that can relay to it.
	Relays []string
	// Dial says this node opens the link and keeps it up.
	Dial bool
	// Cred, if set, gives the team certificate to present when connecting
	// to the node (tunnel.ClientConfig.Cred).
	Cred func() json.RawMessage
}

// sameSpec reports whether two specs reach the same node the same way.
// Cred is a function, so it isn't compared.
func sameSpec(a, b LinkSpec) bool {
	return a.Name == b.Name && a.Kind == b.Kind && a.Fingerprint == b.Fingerprint && a.Token == b.Token &&
		a.Dial == b.Dial && slices.Equal(a.Addrs, b.Addrs) && slices.Equal(a.Relays, b.Relays)
}

// LinkInfo is a link's state, as `ps --all` and the app show it.
type LinkInfo struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Path is the best session's path, or empty when not connected.
	Path Path `json:"path,omitempty"`
	// Via is the relay, for PathRelay.
	Via string `json:"via,omitempty"`
	// Remote is the host the link reached the node at, for a direct or
	// hole-punched link: its address as seen from here. Empty when relayed.
	Remote string `json:"remote,omitempty"`
	// Dialed is the address, one of the link's Addrs as written, that its
	// direct session was dialed at. Empty unless the link is direct.
	Dialed    string `json:"dialed,omitempty"`
	Sessions  int    `json:"sessions"`
	Connected bool   `json:"connected"`
	// DownSince is when a link that is down went down (or was added, if it
	// never came up). WasUp says whether it ever came up.
	DownSince time.Time `json:"downSince,omitzero"`
	WasUp     bool      `json:"wasUp,omitempty"`
	// Attempts is how the last try to reach the node failed, for a link
	// this node opens that is down.
	Attempts []Attempt `json:"attempts,omitempty"`
	// Connecting says the link is down, but never came up and was added
	// less than ConnectGrace ago. Callers show it as connecting rather
	// than as down.
	Connecting bool `json:"connecting,omitempty"`
	// Version is what the node said about its build in the handshake of
	// its best session (while down, its last one). It's zero for a node
	// from before versions or one never reached. Shown is what probing a
	// node from before versions showed, and Probed whether it was probed
	// (tunnel.Peer.Shown). Seen is whether any session ever came up.
	Version wire.Version `json:"version,omitzero"`
	Shown   []string     `json:"shown,omitempty"`
	Probed  bool         `json:"probed,omitempty"`
	Seen    bool         `json:"seen,omitempty"`
	// For a link over the path layer: when it started on it, the NAT kinds
	// (wire.NATOpen and so on) the other end and this one found and whether
	// each NAT keeps a socket's port. ManyPorts says many-ports punching
	// found its direct path.
	PathLayer     bool      `json:"pathLayer,omitempty"`
	PathSince     time.Time `json:"pathSince,omitzero"`
	NAT           string    `json:"nat,omitempty"`
	LocalNAT      string    `json:"localNat,omitempty"`
	NATKeeps      bool      `json:"natKeeps,omitempty"`
	LocalNATKeeps bool      `json:"localNatKeeps,omitempty"`
	ManyPorts     bool      `json:"manyPorts,omitempty"`
}

// ConnectGrace is how long a new link counts as connecting before a link
// that hasn't come up is reported as down.
const ConnectGrace = 10 * time.Second

// session is one tunnel session to a link's node, over one path.
type session struct {
	peer *tunnel.Peer
	path Path
	// via is the relay, for PathRelay.
	via string
	// since is when the session came up.
	since time.Time
	// quiet says a hole-punched session has heard nothing for quietAfter
	// (watchQuiet), so it ranks behind a relayed one until it hears again.
	// Mesh.mu guards it.
	quiet bool
	// pl is the path layer a session over it runs on (paths.go); nil for
	// every other session.
	pl *pathLink
}

// rank orders a link's sessions best first: by path, with a quiet session
// after every session that isn't. A session over the path layer ranks as
// hole punched whichever path it takes, since it moves between them by
// itself, unless it has no path at all.
func (s *session) rank() int {
	if s.pl != nil {
		if !s.pl.ps.Path().Direct && !s.pl.ps.Relayed() {
			return PathRelay.rank() + quietPenalty
		}
		return PathP2P.rank()
	}
	if s.quiet {
		return s.path.rank() + quietPenalty
	}
	return s.path.rank()
}

// livePath is the path a session's bytes take now: for one over the path
// layer, direct (p2p) or the relay.
func (s *session) livePath() (Path, string) {
	if s.pl != nil {
		if s.pl.ps.Path().Direct {
			return PathP2P, ""
		}
		return PathRelay, s.pl.relayVia()
	}
	return s.path, s.via
}

// link is everything this node knows about one other node. Its fields are
// guarded by Mesh.mu.
type link struct {
	spec LinkSpec
	// sessions are ordered best path first.
	sessions []*session
	// stop ends the goroutine that keeps a link this node opens up.
	stop context.CancelFunc
	// lastP2P is when hole punching was last tried on this link, p2pFails
	// how many tries in a row failed, and p2pErr how the last one did.
	lastP2P  time.Time
	p2pFails int
	// lastDirect is when a link that isn't direct last tried its
	// addresses again (directDue). dialed is the address its newest
	// direct session was dialed at.
	lastDirect time.Time
	dialed     string
	p2pErr     string
	// owners are the controllers that introduced this peer (KindPeer):
	// the owners whose projects it may dial here.
	owners map[string]bool
	// attempts, downSince and wasUp say why and since when a link is down.
	attempts  []Attempt
	downSince time.Time
	wasUp     bool
	// last is the newest session's peer, kept after it ends so a link
	// that's down still says which build the node last ran.
	last *tunnel.Peer
}

// remoteHost is the host a direct or hole-punched session reached, without
// its port. A relayed session reached the relay, so it has none.
func (s *session) remoteHost() string {
	if s.pl != nil {
		if r, ok := s.pl.ps.Remote(); ok {
			return r.Addr().String()
		}
		return ""
	}
	if s.path == PathRelay || s.peer == nil {
		return ""
	}
	a := s.peer.RemoteAddr()
	if a == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return ""
	}
	return host
}

// info is the link's state for callers. Mesh.mu is held.
func (l *link) info() LinkInfo {
	i := LinkInfo{Name: l.spec.Name, Kind: l.spec.Kind, Sessions: len(l.sessions)}
	if len(l.sessions) > 0 {
		i.Path, i.Via = l.sessions[0].livePath()
		i.Connected = true
		if pl := l.sessions[0].pl; pl != nil {
			peer, local := pl.ps.PeerInfo().NAT, pl.ps.Info().NAT
			i.PathLayer, i.PathSince = true, pl.since
			i.NAT, i.LocalNAT = peer.Kind, local.Kind
			i.NATKeeps, i.LocalNATKeeps = peer.Preserves, local.Preserves
			i.ManyPorts = pl.ps.Path().ManyPorts
		}
		i.Remote = l.sessions[0].remoteHost()
		if l.sessions[0].path == PathDirect {
			i.Dialed = l.dialed
		}
	} else {
		i.DownSince, i.Attempts = l.downSince, append([]Attempt(nil), l.attempts...)
		i.Connecting = !l.wasUp && !l.downSince.IsZero() && time.Since(l.downSince) < ConnectGrace
	}
	i.WasUp = l.wasUp
	if p := l.versionPeer(); p != nil {
		i.Version, i.Seen = p.Version, true
		i.Shown, i.Probed = p.Shown()
	}
	return i
}

// versionPeer is the session whose version the link reports: its best,
// or while down its last.
func (l *link) versionPeer() *tunnel.Peer {
	if len(l.sessions) > 0 {
		return l.sessions[0].peer
	}
	return l.last
}
