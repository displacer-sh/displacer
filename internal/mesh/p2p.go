package mesh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/stun/v4"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// p2pTimeout bounds one try at hole punching, from gathering candidates to
// the QUIC handshake.
const p2pTimeout = 20 * time.Second

// p2p is a node's hole punching.
//
// The node that dials a relayed link gathers its ICE candidates (host
// addresses, and its public address from the hub's STUN responder) and
// sends them with its ICE credentials as a p2p RPC over the relayed
// session. The other node answers with its own. Both run ICE's
// connectivity checks (pion/ice), and QUIC then runs over the pair ICE
// picked. It uses the same certificates, fingerprint checks and Hello as
// any link, with the dialing node as the client (tunnel.ClientQUIC). Each
// displacer stream is a QUIC stream.
//
// Earlier builds ran TLS and yamux over a WebRTC data channel (SCTP over
// DTLS) on the same ICE pair. That moved a small fraction of what QUIC
// does at 50 ms of latency and stalled every stream behind a download.
// WireGuard would punch through no more NATs than ICE, since it needs the
// same STUN lookup and simultaneous sends, and it would replace the pinned
// TLS identities every other path uses.
type p2p struct {
	loopback bool
	net      *bufferedNet

	mu sync.Mutex
	// answering counts each node's offers being answered: ICE agents
	// gathering or waiting for that node's connectivity checks.
	answering map[string]int
}

// maxAnswering bounds the offers one node may have answered at once. Each
// holds an ICE agent and its sockets for up to twice p2pTimeout, so a node
// that keeps sending offers would otherwise hold any number of them.
const maxAnswering = 2

// reserve takes one of node's answering slots, or reports there is none.
func (pp *p2p) reserve(node string) bool {
	pp.mu.Lock()
	defer pp.mu.Unlock()
	if pp.answering[node] >= maxAnswering {
		return false
	}
	pp.answering[node]++
	return true
}

// release gives back a slot reserve took.
func (pp *p2p) release(node string) {
	pp.mu.Lock()
	defer pp.mu.Unlock()
	if pp.answering[node]--; pp.answering[node] <= 0 {
		delete(pp.answering, node)
	}
}

// newP2P sets up hole punching for m. Loopback lets ICE use loopback
// candidates, for tests.
func newP2P(loopback bool, m *Mesh) *p2p {
	return &p2p{loopback: loopback, net: newBufferedNet(m.cfg.Log), answering: map[string]int{}}
}

// stunURLs are the STUN servers of the hubs this node is connected to.
func (m *Mesh) stunURLs() []*stun.URI {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*stun.URI
	for _, l := range m.links {
		if l.spec.Kind != KindHub || len(l.sessions) == 0 || len(l.spec.Addrs) == 0 {
			continue
		}
		port := l.sessions[0].peer.Auth.STUN
		host, _, err := net.SplitHostPort(l.spec.Addrs[0])
		if port == "" || err != nil {
			continue
		}
		if u, err := stun.ParseURI("stun:" + net.JoinHostPort(host, port)); err == nil {
			out = append(out, u)
		}
	}
	return out
}

// quietLogs keeps pion's own logging off stderr. Failures reach the mesh's
// log as errors. It is never written to.
var quietLogs = &logging.DefaultLoggerFactory{Writer: io.Discard, DefaultLogLevel: logging.LogLevelDisabled}

// newAgent is an ICE agent for one try at hole punching. It uses UDP host
// and server-reflexive candidates only, no mDNS, and sockets with large
// buffers (bufferedNet).
func (m *Mesh) newAgent() (*ice.Agent, error) {
	opts := []ice.AgentOption{
		ice.WithNet(m.p2p.net),
		ice.WithUrls(m.stunURLs()),
		ice.WithNetworkTypes([]ice.NetworkType{ice.NetworkTypeUDP4, ice.NetworkTypeUDP6}),
		ice.WithCandidateTypes([]ice.CandidateType{ice.CandidateTypeHost, ice.CandidateTypeServerReflexive}),
		ice.WithMulticastDNSMode(ice.MulticastDNSModeDisabled),
		ice.WithDisconnectedTimeout(10 * time.Second),
		ice.WithFailedTimeout(25 * time.Second),
		ice.WithKeepaliveInterval(2 * time.Second),
		ice.WithLoggerFactory(quietLogs),
	}
	if m.p2p.loopback {
		opts = append(opts, ice.WithIncludeLoopback())
	}
	return ice.NewAgentWithOptions(opts...)
}

// gather collects every local candidate, so one message carries them all.
// Pion signals the end of gathering with a nil candidate.
func gather(ctx context.Context, a *ice.Agent) ([]string, error) {
	done := make(chan []string, 1)
	var cands []string
	if err := a.OnCandidate(func(c ice.Candidate) {
		if c == nil {
			done <- cands
			return
		}
		cands = append(cands, c.Marshal())
	}); err != nil {
		return nil, err
	}
	if err := a.GatherCandidates(); err != nil {
		return nil, err
	}
	select {
	case c := <-done:
		if len(c) == 0 {
			return nil, errors.New("no local UDP address to offer")
		}
		return c, nil
	case <-ctx.Done():
		return nil, errors.New("timed out gathering candidates")
	}
}

// addRemote gives a the other node's candidates, skipping any it can't
// parse or use. It fails only if none is usable.
func addRemote(a *ice.Agent, cands []string) error {
	n := 0
	for _, s := range cands {
		c, err := ice.UnmarshalCandidate(s)
		if err != nil {
			continue
		}
		if a.AddRemoteCandidate(c) == nil {
			n++
		}
	}
	if n == 0 {
		return errors.New("the other node offered no usable candidate")
	}
	return nil
}

// offer makes an ICE agent and what to send the other node: the agent's
// credentials and every local candidate.
func (m *Mesh) offer(ctx context.Context) (*ice.Agent, wire.P2PParams, error) {
	a, err := m.newAgent()
	if err != nil {
		return nil, wire.P2PParams{}, err
	}
	cands, err := gather(ctx, a)
	if err != nil {
		_ = a.Close()
		return nil, wire.P2PParams{}, err
	}
	ufrag, pwd, err := a.GetLocalUserCredentials()
	if err != nil {
		_ = a.Close()
		return nil, wire.P2PParams{}, err
	}
	return a, wire.P2PParams{Ufrag: ufrag, Pwd: pwd, Candidates: cands}, nil
}

// upgrade tries to replace a relayed session to spec's node with a
// hole-punched one. A node whose version lacks FeatP2PQUIC is refused
// before anything is sent. A node from before versions says nothing about
// its features, so it is tried as before. The ICE agent lives as long as
// the hole-punched session.
func (m *Mesh) upgrade(ctx context.Context, spec LinkSpec, relayed *tunnel.Peer) error {
	if v := relayed.Version; !v.Legacy() && !v.Has(wire.FeatP2PQUIC) {
		return &wire.FeatureError{Node: spec.Name, Version: v, Feature: wire.FeatP2PQUIC}
	}
	link := ctx
	ctx, cancel := context.WithTimeout(ctx, p2pTimeout)
	defer cancel()
	a, ours, err := m.offer(ctx)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = a.Close()
		}
	}()
	var theirs wire.P2PParams
	if err := relayed.Call(ctx, wire.MP2P, ours, &theirs); err != nil {
		return olderBuild(spec.Name, err)
	}
	if err := addRemote(a, theirs.Candidates); err != nil {
		return err
	}
	conn, err := a.Dial(ctx, theirs.Ufrag, theirs.Pwd)
	if err != nil {
		return fmt.Errorf("no direct UDP path: %w", err)
	}
	var pc net.PacketConn = icePacketConn{conn}
	if m.cfg.punched != nil {
		pc = m.cfg.punched(pc)
	}
	p, err := tunnel.ClientQUIC(ctx, pc, conn.RemoteAddr(), m.clientConfig(spec))
	if err != nil {
		return fmt.Errorf("QUIC handshake: %w", err)
	}
	ok = true
	return m.adopt(link, p, spec, PathP2P, "", func() { _ = a.Close() })
}

// olderBuild says plainly when the other node doesn't know the p2p RPC:
// it runs a build from before hole punching moved to QUIC.
func olderBuild(node string, err error) error {
	if s := err.Error(); strings.Contains(s, "unknown method") || strings.Contains(s, "may not rpc") {
		return fmt.Errorf("%s runs an older build of displacer that hole punches with WebRTC; rebuild and redeploy it (every node needs the same build): %w", node, err)
	}
	return err
}

// errNewerBuild answers an older node's WebRTC offer.
func errNewerBuild(from string) error {
	return fmt.Errorf("this node's displacer hole punches with QUIC, not WebRTC; rebuild and redeploy %s (every node needs the same build)", from)
}

// answer takes an offer from p, answers it, and accepts the session that
// arrives over the pair ICE finds.
func (m *Mesh) answer(p *tunnel.Peer, params json.RawMessage) (*wire.P2PParams, error) {
	if m.p2p == nil {
		return nil, errors.New("this node doesn't hole punch")
	}
	var theirs wire.P2PParams
	if err := json.Unmarshal(params, &theirs); err != nil {
		return nil, err
	}
	if !m.p2p.reserve(p.Name) {
		return nil, fmt.Errorf("already answering %d offers from %s", maxAnswering, p.Name)
	}
	ctx, cancel := context.WithTimeout(m.ctx, p2pTimeout)
	defer cancel()
	a, ours, err := m.offer(ctx)
	if err != nil {
		m.p2p.release(p.Name)
		return nil, err
	}
	if err := addRemote(a, theirs.Candidates); err != nil {
		_ = a.Close()
		m.p2p.release(p.Name)
		return nil, err
	}
	if !m.goTracked(func() {
		defer m.p2p.release(p.Name)
		m.acceptP2P(p.Name, a, theirs)
	}) {
		_ = a.Close()
		m.p2p.release(p.Name)
		return nil, errClosed
	}
	return &ours, nil
}

// acceptP2P waits for the hole-punched session from the node that sent an
// offer, and attaches it if the session's node is the one that sent the
// offer. It runs on a goroutine the mesh owns and gives up after twice
// p2pTimeout.
func (m *Mesh) acceptP2P(from string, a *ice.Agent, theirs wire.P2PParams) {
	ctx, cancel := context.WithTimeout(m.ctx, 2*p2pTimeout)
	defer cancel()
	conn, err := a.Accept(ctx, theirs.Ufrag, theirs.Pwd)
	if err != nil {
		_ = a.Close()
		m.cfg.Log.Debug("no direct UDP path", "node", from, "err", err)
		return
	}
	tp, err := tunnel.ServerQUIC(ctx, icePacketConn{conn}, m.serverConfig())
	if err != nil || tp.Name != from {
		if err == nil {
			_ = tp.Close()
			err = fmt.Errorf("expected %s, got %s", from, tp.Name)
		}
		_ = a.Close()
		m.cfg.Log.Info("hole-punched handshake failed", "node", from, "err", err)
		return
	}
	m.attach(m.ctx, tp, PathP2P, "", func() { _ = a.Close() })
}
