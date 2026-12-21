package mesh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sort"
	"sync"
	"time"

	"displacer.sh/displacer/internal/pathsock"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// linkWait is how long Session and Dial wait for a node's link to come up.
const linkWait = 10 * time.Second

// Config is a mesh node's settings.
type Config struct {
	Name     string
	Identity *tunnel.Identity
	Role     Role
	// Token is what a node presents to be accepted as a controller (agents)
	// or member (hubs). Laptops have none.
	Token string
	// Handler serves runtime streams (dial, rpc, build). Hubs have none.
	Handler tunnel.Handler
	// Pins records the first certificate each member name registered with
	// (hubs only).
	Pins Pins
	// NodeTokens, if set, are one-time tokens each only one name may
	// register with (hubs only, from `displacer machine new`).
	NodeTokens NodeTokens
	// STUNPort is the UDP port of the hub's STUN responder (hubs only).
	STUNPort string
	// OnChange is told when a link's best path changes, including to none.
	// It runs with the mesh locked, so it must not block or call the mesh.
	OnChange func(LinkInfo)
	// RPCs are extra methods this node answers (see RPC).
	RPCs map[string]RPC
	// TeamAuth, if set, decides about a client that presents a team
	// credential (wire.Hello.Cred) and no token. It checks the credential
	// against the client's TLS fingerprint and returns how to treat it
	// (Kind, and Owner for a controller). An error refuses the client.
	TeamAuth func(cred json.RawMessage, node, fingerprint string) (tunnel.Auth, error)
	// TokenAuth, if set, decides about a client that proved Token, in
	// place of making it a controller (a machine's join code makes it
	// KindEnroll). An error refuses the client.
	TokenAuth func(node, fingerprint string) (tunnel.Auth, error)
	// PeerCheck, if set, must accept every introduced peer (KindPeer):
	// when it's introduced, when it connects in and when this node
	// connects to it.
	PeerCheck func(node, fingerprint string) error
	// PeerCred, if set, is the credential this node presents to the peers
	// it is introduced to (LinkSpec.Cred).
	PeerCred func() json.RawMessage
	// ReachedAs, if set, is told the name a laptop or another team machine
	// dialed this node by (tunnel.Peer.ReachedAs), for each session it
	// accepts from one. Only team sessions count, so a stranger can't add
	// names. It must not block.
	ReachedAs func(name string)
	// Loopback lets hole punching use loopback candidates, for tests.
	Loopback bool
	// LegacyP2P keeps links on the hole punching of builds before the path
	// layer (ICE, then QUIC over the pair it found) even with nodes that
	// have wire.FeatLinkQUIC.
	LegacyP2P bool
	// Version, if set, is sent in handshakes in place of this build's, for
	// tests.
	Version *wire.Version
	Log     *slog.Logger

	// punched, if set, wraps the datagram connection of each hole-punched
	// session this node opens, so tests can cut the path.
	punched func(net.PacketConn) net.PacketConn
	// pathNet, if set, is where the path layer opens its sockets, so tests
	// can cut its direct paths.
	pathNet pathsock.Network
}

// Mesh is one node's links to other nodes. Its methods are safe for
// concurrent use.
type Mesh struct {
	cfg Config
	ctx context.Context
	end context.CancelFunc
	wg  sync.WaitGroup
	p2p *p2p

	// relays are the streams this node relays now (relays.go).
	relays relays

	mu    sync.Mutex
	links map[string]*link
	// changed is closed and replaced on every session change.
	changed chan struct{}
}

// New starts a mesh node. Close stops it.
func New(ctx context.Context, cfg Config) *Mesh {
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	ctx, end := context.WithCancel(ctx)
	m := &Mesh{cfg: cfg, ctx: ctx, end: end, links: map[string]*link{}, changed: make(chan struct{})}
	if cfg.Role != RoleHub {
		m.p2p = newP2P(cfg.Loopback, m)
	}
	return m
}

// Name is this node's name.
func (m *Mesh) Name() string { return m.cfg.Name }

// Close ends every session and waits for the mesh's goroutines.
func (m *Mesh) Close() {
	m.end()
	m.mu.Lock()
	for _, l := range m.links {
		for _, s := range l.sessions {
			_ = s.peer.Close()
		}
	}
	m.mu.Unlock()
	m.wg.Wait()
}

// errClosed is a session refused because the mesh is closing or its link
// was removed.
var errClosed = errors.New("mesh closed or link removed")

// goTracked runs f on a goroutine that Close waits for, and reports
// whether it did: once Close has begun it runs nothing.
func (m *Mesh) goTracked(f func()) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.goTrackedLocked(f)
}

// goTrackedLocked is goTracked with m.mu held. Close cancels m.ctx before
// it takes m.mu and waits, so every Add here happens before that Wait.
func (m *Mesh) goTrackedLocked(f func()) bool {
	if m.ctx.Err() != nil {
		return false
	}
	m.wg.Go(f)
	return true
}

// AddLink adds or updates a link. A link this node dials is kept up until
// RemoveLink or Close. An unchanged spec is a no-op.
func (m *Mesh) AddLink(spec LinkSpec) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.addLinkLocked(spec)
}

// addLinkLocked is AddLink with m.mu held. A spec with another certificate
// names a different node, so the old node's sessions are closed.
func (m *Mesh) addLinkLocked(spec LinkSpec) {
	l := m.links[spec.Name]
	if l != nil && sameSpec(l.spec, spec) {
		return
	}
	if l == nil {
		l = &link{downSince: time.Now()}
		m.links[spec.Name] = l
	}
	if l.stop != nil {
		l.stop()
		l.stop = nil
	}
	if l.spec.Fingerprint != "" && l.spec.Fingerprint != spec.Fingerprint {
		for _, s := range l.sessions {
			_ = s.peer.Close()
		}
	}
	if !slices.Equal(l.spec.Addrs, spec.Addrs) {
		l.lastDirect = time.Time{} // new addresses: try them at once
	}
	l.spec = spec
	if spec.Dial {
		ctx, stop := context.WithCancel(m.ctx)
		l.stop = stop
		m.goTrackedLocked(func() { m.maintain(ctx, spec.Name) })
	}
}

// RemoveLink stops dialing a node and closes its sessions.
func (m *Mesh) RemoveLink(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.links[name]; l != nil {
		if l.stop != nil {
			l.stop()
		}
		for _, s := range l.sessions {
			_ = s.peer.Close()
		}
		delete(m.links, name)
	}
}

// Spec returns the spec of a link, if there is one.
func (m *Mesh) Spec(name string) (LinkSpec, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.links[name]; l != nil {
		return l.spec, true
	}
	return LinkSpec{}, false
}

// Peer returns the best session to a node.
func (m *Mesh) Peer(name string) (*tunnel.Peer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.links[name]; l != nil && len(l.sessions) > 0 {
		return l.sessions[0].peer, nil
	}
	return nil, fmt.Errorf("node %s is not connected", name)
}

// PeerByFingerprint returns the best session to the connected node whose
// certificate is fp.
func (m *Mesh) PeerByFingerprint(fp string) (*tunnel.Peer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.links {
		for _, s := range l.sessions {
			if s.peer.Fingerprint == fp {
				return s.peer, nil
			}
		}
	}
	return nil, fmt.Errorf("no node with certificate %.12s… is connected", fp)
}

// Disconnect closes every session with the certificate fp and reports how
// many it closed. Refusing its next one is the caller's to do.
func (m *Mesh) Disconnect(fp string) int {
	m.mu.Lock()
	var ps []*tunnel.Peer
	for _, l := range m.links {
		for _, s := range l.sessions {
			if s.peer.Fingerprint == fp {
				ps = append(ps, s.peer)
			}
		}
	}
	m.mu.Unlock()
	for _, p := range ps {
		_ = p.Close()
	}
	return len(ps)
}

// WaitPeer waits until a node is connected and returns its best session.
func (m *Mesh) WaitPeer(ctx context.Context, name string) (*tunnel.Peer, error) {
	for {
		m.mu.Lock()
		ch := m.changed
		m.mu.Unlock()
		p, err := m.Peer(name)
		if err == nil {
			return p, nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, err
		case <-m.ctx.Done():
			return nil, errors.New("mesh closed")
		}
	}
}

// Session returns the best session to a node, waiting briefly for its
// link.
func (m *Mesh) Session(ctx context.Context, name string) (*tunnel.Peer, error) {
	wctx, cancel := context.WithTimeout(ctx, linkWait)
	defer cancel()
	return m.WaitPeer(wctx, name)
}

// Dial opens a connection to a service on a node, waiting briefly for the
// node's link. It is a node.PeerDialer.
//
// It dials with DialOn, so a dial on a hole-punched path that goes quiet
// moves to the relay.
func (m *Mesh) Dial(ctx context.Context, peer, owner, project, service string, port int) (net.Conn, error) {
	wctx, cancel := context.WithTimeout(ctx, linkWait)
	defer cancel()
	p, err := m.WaitPeer(wctx, peer)
	if err != nil {
		return nil, err
	}
	return m.DialOn(ctx, p, owner, project, service, port)
}

// Links lists every link, sorted by name.
func (m *Mesh) Links() []LinkInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]LinkInfo, 0, len(m.links))
	for _, l := range m.links {
		out = append(out, l.info())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
