package mesh

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"displacer.sh/displacer/internal/pathsock"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// A link between two nodes that both have wire.FeatLinkQUIC runs one QUIC
// connection over the path layer (internal/pathsock). The node that opens
// the link sets it up over the relayed session it already has: it opens a
// second relayed stream that starts with wire.PathsPreamble, and runs QUIC
// over the datagrams that stream carries. The two ends then find a direct
// path between them and the connection moves to it, and back to the relay
// when it dies, without dropping a stream. The yamux session over the relay
// closes once its streams finish.
const (
	// pathIdle is how long a link's QUIC connection may hear nothing
	// before it ends. The path layer moves to the relay within seconds of a
	// direct path dying, and the relay is opened again when it ends, so
	// this only runs out when every path is gone.
	pathIdle = 30 * time.Second
	// pathDead is how long a link may have neither a relayed nor a direct
	// path before it closes, so the mesh opens it again. The other end
	// went away or restarted; waiting for pathIdle would leave the link
	// looking up while nothing gets through.
	pathDead = 4 * time.Second
	// pathRetry is how soon setting up the path layer is tried again after
	// it failed.
	pathRetry = 15 * time.Second
	// pathKeyLabel names the key pings are signed with, exported from the
	// QUIC connection's TLS session.
	pathKeyLabel = "displacer pathsock ping key"
)

// pathLink is one link's path layer.
type pathLink struct {
	id     string
	node   string
	opener bool
	ps     *pathsock.Conn
	peer   atomic.Pointer[tunnel.Peer] // the session over ps, once it's up
	info   chan struct{}               // signalled when this end's PathInfo changes
	since  time.Time

	mu  sync.Mutex
	key []byte
	via string // the relay its relayed stream goes through
}

func newPathLink(id, node, via string, opener bool) *pathLink {
	return &pathLink{id: id, node: node, via: via, opener: opener, info: make(chan struct{}, 1), since: time.Now()}
}

func (pl *pathLink) relayVia() string {
	pl.mu.Lock()
	defer pl.mu.Unlock()
	return pl.via
}

// mac proves a node holds the link's key.
func (pl *pathLink) mac() string {
	pl.mu.Lock()
	defer pl.mu.Unlock()
	h := hmac.New(sha256.New, pl.key)
	h.Write([]byte(pl.id))
	return hex.EncodeToString(h.Sum(nil))
}

// linkQUIC reports whether a link to p's node should run over the path
// layer: both ends have it, this node hole punches, and it isn't turned off.
func (m *Mesh) linkQUIC(p *tunnel.Peer) bool {
	return m.p2p != nil && !m.cfg.LegacyP2P && p.Has(wire.FeatLinkQUIC)
}

// pathConfig is the path layer's configuration for a link.
func (m *Mesh) pathConfig(pl *pathLink) pathsock.Config {
	var nw pathsock.Network = pathsock.System{Sized: m.p2p.net.size}
	if m.cfg.pathNet != nil {
		nw = m.cfg.pathNet
	}
	return pathsock.Config{
		Net:      nw,
		STUN:     m.stunAddrs,
		Loopback: m.cfg.Loopback,
		Log:      m.cfg.Log.With("node", pl.node),
		OnInfo: func(wire.PathInfo) {
			select {
			case pl.info <- struct{}{}:
			default:
			}
		},
		OnPath: func(pathsock.Path) {
			// The old path's packet size may not fit the new one.
			if p := pl.peer.Load(); p != nil {
				p.ResetPathMTU()
			}
			m.pathChanged(pl.node)
		},
	}
}

// pathChanged re-ranks a link's sessions after its path layer moved.
func (m *Mesh) pathChanged(node string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.links[node]; l != nil {
		l.sortSessions()
		m.notifyLocked(l)
	}
}

// stunAddrs are the STUN servers of the hubs this node is connected to,
// resolved.
func (m *Mesh) stunAddrs() []netip.AddrPort {
	var out []netip.AddrPort
	for _, u := range m.stunURLs() {
		ctx, cancel := context.WithTimeout(m.ctx, 2*time.Second)
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Host)
		cancel()
		if err != nil {
			continue
		}
		for _, ip := range ips {
			out = append(out, netip.AddrPortFrom(ip.Unmap(), uint16(u.Port)))
		}
	}
	return out
}

// pathUpgrade moves a relayed link to the path layer: a new relayed stream
// through the same relay carries its datagrams, QUIC runs over them, and
// the new session takes the link's new streams.
func (m *Mesh) pathUpgrade(ctx context.Context, spec LinkSpec, relayed *session) error {
	link := ctx
	ctx, cancel := context.WithTimeout(ctx, p2pTimeout)
	defer cancel()
	id := randomID()
	c, err := m.relayStream(ctx, relayed.via, spec.Name)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(c, "%s new %s\n", wire.PathsPreamble, id); err != nil {
		_ = c.Close()
		return err
	}
	pl := newPathLink(id, spec.Name, relayed.via, true)
	ps, err := pathsock.New(m.ctx, m.pathConfig(pl))
	if err != nil {
		_ = c.Close()
		return err
	}
	pl.ps = ps
	ps.SetRelay(c)
	cc := m.clientConfig(spec)
	cc.QUICIdle = pathIdle
	cc.PathMTU = ps.DontFragment()
	p, err := tunnel.ClientQUIC(ctx, ps, pathsock.PeerAddr, cc)
	if err != nil {
		_ = ps.Close()
		return fmt.Errorf("QUIC over the relay: %w", err)
	}
	if err := m.keyPath(pl, p); err != nil {
		_ = p.Close()
		_ = ps.Close()
		return err
	}
	ctl, err := p.Open(wire.Header{Op: wire.OpPaths})
	if err != nil {
		_ = p.Close()
		_ = ps.Close()
		return err
	}
	if err := m.adoptPath(link, p, spec, pl); err != nil {
		_ = ctl.Close()
		return err
	}
	m.goTracked(func() { m.runPathControl(pl, p, ctl) })
	return nil
}

// adoptPath is adopt for a session over the path layer.
func (m *Mesh) adoptPath(link context.Context, p *tunnel.Peer, spec LinkSpec, pl *pathLink) error {
	if p.Name != spec.Name {
		_ = p.Close()
		_ = pl.ps.Close()
		return fmt.Errorf("expected node %s, reached %s", spec.Name, p.Name)
	}
	p.Auth.Kind = spec.Kind
	if !m.attachWith(link, p, PathP2P, pl.relayVia(), pl, func() { _ = pl.ps.Close() }) {
		return errClosed
	}
	return nil
}

// keyPath gives the path layer the key both ends export from the session.
func (m *Mesh) keyPath(pl *pathLink, p *tunnel.Peer) error {
	key, err := p.ExportKey(pathKeyLabel, 32)
	if err != nil {
		return err
	}
	pl.mu.Lock()
	pl.key = key
	pl.mu.Unlock()
	pl.peer.Store(p)
	pl.ps.SetKey(key)
	return nil
}

// acceptPaths takes a relayed stream that started with the paths preamble
// (line), from node via relay: a new link's datagrams, or an existing
// link's again.
func (m *Mesh) acceptPaths(relay *tunnel.Peer, node string, c net.Conn, line string) {
	f := strings.Fields(line)
	switch {
	case m.p2p == nil:
		m.cfg.Log.Info("refused a link over the path layer: this node doesn't hole punch", "from", node)
	case len(f) == 3 && f[1] == "new":
		m.acceptNewPath(relay, node, c, f[2])
		return
	case len(f) == 4 && f[1] == "again":
		if pl := m.pathByID(f[2], node); pl != nil && hmac.Equal([]byte(f[3]), []byte(pl.mac())) {
			pl.mu.Lock()
			pl.via = relay.Name
			pl.mu.Unlock()
			pl.ps.SetRelay(c)
			m.cfg.Log.Info("link's relayed path is back", "node", node, "via", relay.Name)
			return
		}
		m.cfg.Log.Info("refused a relayed path for a link this node doesn't hold", "from", node)
	default:
		m.cfg.Log.Info("bad paths preamble", "from", node)
	}
	_ = c.Close()
}

// acceptNewPath runs the accepting side of a new link over the path layer.
func (m *Mesh) acceptNewPath(relay *tunnel.Peer, node string, c net.Conn, id string) {
	pl := newPathLink(id, node, relay.Name, false)
	ps, err := pathsock.New(m.ctx, m.pathConfig(pl))
	if err != nil {
		_ = c.Close()
		return
	}
	pl.ps = ps
	ps.SetRelay(c)
	sc := m.serverConfig()
	sc.QUICIdle = pathIdle
	sc.PathMTU = ps.DontFragment()
	ctx, cancel := context.WithTimeout(m.ctx, p2pTimeout)
	defer cancel()
	tp, err := tunnel.ServerQUIC(ctx, ps, sc)
	if err == nil && tp.Name != node {
		_ = tp.Close()
		err = fmt.Errorf("expected %s, got %s", node, tp.Name)
	}
	if err == nil {
		err = m.keyPath(pl, tp)
	}
	if err != nil {
		_ = ps.Close()
		m.cfg.Log.Info("link over the path layer failed", "node", node, "err", err)
		return
	}
	m.attachWith(m.ctx, tp, PathP2P, relay.Name, pl, func() { _ = ps.Close() })
}

// pathByID is the path layer of node's link with id, if this node holds it.
func (m *Mesh) pathByID(id, node string) *pathLink {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.links[node]; l != nil {
		for _, s := range l.sessions {
			if s.pl != nil && s.pl.id == id {
				return s.pl
			}
		}
	}
	return nil
}

// pathOf is the path layer p's session runs over, if any.
func (m *Mesh) pathOf(p *tunnel.Peer) *pathLink {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.links[p.Name]; l != nil {
		for _, s := range l.sessions {
			if s.peer == p {
				return s.pl
			}
		}
	}
	return nil
}

// servePaths runs the control stream the other end opened on a session
// over the path layer.
func (m *Mesh) servePaths(p *tunnel.Peer, c net.Conn) {
	pl := m.pathOf(p)
	if pl == nil {
		tunnel.Reply(c, nil, errors.New("this session doesn't run over the path layer"))
		_ = c.Close()
		return
	}
	m.runPathControl(pl, p, c)
}

// runPathControl sends this end's PathInfo whenever it changes and takes
// the other end's, until the stream or the session ends.
func (m *Mesh) runPathControl(pl *pathLink, p *tunnel.Peer, c net.Conn) {
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(m.ctx, func() { _ = c.Close() })
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		r := bufio.NewReader(c)
		for {
			var in wire.PathInfo
			if err := wire.ReadJSONLine(r, &in); err != nil {
				return
			}
			pl.ps.SetPeerInfo(in)
		}
	}()
	send := func() bool { return wire.WriteJSONLine(c, pl.ps.Info()) == nil }
	if !send() {
		return
	}
	for {
		select {
		case <-pl.info:
			if !send() {
				return
			}
		case <-done:
			return
		case <-p.Done():
			return
		}
	}
}

// watchPathless closes p, a session over pl's path layer, once it has had
// no path for pathDead. It runs as long as the session does, apart from the
// control stream: a node that goes away may end that stream first, and
// nothing after it gets through.
func (m *Mesh) watchPathless(pl *pathLink, p *tunnel.Peer) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var pathless time.Time
	for {
		select {
		case now := <-tick.C:
			switch {
			case pl.ps.Relayed() || pl.ps.Path().Direct:
				pathless = time.Time{}
			case pathless.IsZero():
				pathless = now
			case now.Sub(pathless) >= pathDead:
				m.cfg.Log.Info("link has no path left; closing it", "node", pl.node)
				_ = p.Close()
				return
			}
		case <-p.Done():
			return
		case <-m.ctx.Done():
			return
		}
	}
}

// reattach opens a new relayed stream for a link whose relayed path ended,
// through the first of spec's relays that gets one.
func (m *Mesh) reattach(ctx context.Context, spec LinkSpec, pl *pathLink) error {
	var errs []error
	for _, r := range spec.Relays {
		c, err := m.relayStream(ctx, r, spec.Name)
		if err == nil {
			_, err = fmt.Fprintf(c, "%s again %s %s\n", wire.PathsPreamble, pl.id, pl.mac())
			if err != nil {
				_ = c.Close()
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("via %s: %w", r, err))
			continue
		}
		pl.mu.Lock()
		pl.via = r
		pl.mu.Unlock()
		pl.ps.SetRelay(c)
		return nil
	}
	return errors.Join(errs...)
}

// randomID is a link's ID on the path layer.
func randomID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// bufConn is a connection whose first bytes were read into a buffer.
type bufConn struct {
	net.Conn
	r io.Reader
}

func (c bufConn) Read(b []byte) (int, error) { return c.r.Read(b) }
