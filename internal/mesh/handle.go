package mesh

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// handle serves a stream another node opened: mesh operations here, runtime
// ones by the configured handler. What a node may open depends on its
// session's kind:
//
//   - a client, syncing device, enrolling node or control plane may call
//     only the extra RPCs listed for its kind;
//   - a controller may use the whole runtime;
//   - agents and introduced peers may only dial services and send volumes
//     they hold a ticket for (the runtime checks it), and a peer may dial
//     only the projects of owners who introduced it;
//   - a hub, or a hub's member, may relay and call the extra RPCs listed
//     for its kind. It never reaches the runtime and never hole punches,
//     since only the two ends of a link punch through.
func (m *Mesh) handle(p *tunnel.Peer, h wire.Header, c net.Conn) {
	hub := p.Auth.Kind == KindHub || p.Auth.Kind == KindMember
	switch {
	case rpcOnly(p.Auth.Kind) && !m.hasRPC(p, h):
		tunnel.Reply(c, nil, fmt.Errorf("%s may not %s here", p.Name, opName(h)))
		_ = c.Close()
	case h.Op == wire.OpRelay:
		m.relay(p, h, c)
	case h.Op == wire.OpRelayed:
		m.relayed(p, h, c)
	case h.Op == wire.OpRPC && h.Method == wire.MIntroduce:
		defer func() { _ = c.Close() }()
		tunnel.Reply(c, nil, m.introduced(p, h.Params))
	case h.Op == wire.OpPaths && !hub:
		m.servePaths(p, c)
	case h.Op == wire.OpRPC && h.Method == wire.MP2P && !hub:
		defer func() { _ = c.Close() }()
		res, err := m.answer(p, h.Params)
		tunnel.Reply(c, res, err)
	case h.Op == wire.OpRPC && h.Method == wire.MICE && !hub:
		defer func() { _ = c.Close() }()
		tunnel.Reply(c, nil, errNewerBuild(p.Name))
	case m.hasRPC(p, h):
		r, _ := m.extraRPC(p, h)
		m.serveRPC(r, p, h, c)
	case p.Auth.Kind == KindPeer && h.Op == wire.OpDial && !m.introducedBy(p.Name, h.Owner):
		tunnel.Reply(c, nil, fmt.Errorf("%s wasn't introduced here by the owner of that project", p.Name))
		_ = c.Close()
	case m.cfg.Handler != nil && (p.Auth.Kind == KindController || peerOp(h.Op) && !hub):
		m.cfg.Handler(p, h, c)
	default:
		tunnel.Reply(c, nil, fmt.Errorf("%s may not %s here", p.Name, h.Op))
		_ = c.Close()
	}
}

// relay joins a stream from p to a new one to h.Node. Hubs and laptops
// relay; agents and control planes don't. The two ends run their own
// handshake through it, so this node only ever sees ciphertext. A relay
// never resolves a service: it only joins two streams.
func (m *Mesh) relay(p *tunnel.Peer, h wire.Header, c net.Conn) {
	if m.cfg.Role == RoleAgent || m.cfg.Role == RoleControl {
		tunnel.Reply(c, nil, fmt.Errorf("%s nodes don't relay", m.cfg.Role))
		_ = c.Close()
		return
	}
	target, err := m.Peer(h.Node)
	if err != nil || h.Node == p.Name {
		if err == nil {
			err = errors.New("can't relay a node to itself")
		}
		tunnel.Reply(c, nil, err)
		_ = c.Close()
		return
	}
	ctx, cancel := context.WithTimeout(m.ctx, relayTimeout)
	up, err := target.OpenAndWait(ctx, wire.Header{Op: wire.OpRelayed, Node: p.Name})
	cancel()
	if err != nil {
		tunnel.Reply(c, nil, fmt.Errorf("relay to %s: %w", h.Node, err))
		_ = c.Close()
		return
	}
	tunnel.Reply(c, nil, nil)
	m.cfg.Log.Debug("relaying", "from", p.Name, "to", h.Node)
	r := m.relays.add(p.Name, h.Node)
	defer m.relays.remove(r)
	tunnel.Pipe(r.count(c, &r.out), r.count(up, &r.in))
}

// relayed accepts a session from h.Node arriving through p. The session
// runs its own handshake, so it is admitted on its own certificate, not
// the relay's.
//
// A stream that starts with wire.PathsPreamble instead of TLS carries a
// link's datagrams for the path layer (acceptPaths).
func (m *Mesh) relayed(p *tunnel.Peer, h wire.Header, c net.Conn) {
	tunnel.Reply(c, nil, nil)
	br := bufio.NewReader(c)
	_ = c.SetReadDeadline(time.Now().Add(relayTimeout))
	first, err := br.Peek(1)
	if err == nil && first[0] == wire.PathsPreamble[0] {
		line, lerr := br.ReadString('\n')
		_ = c.SetReadDeadline(time.Time{})
		if lerr != nil || !strings.HasPrefix(line, wire.PathsPreamble+" ") {
			_ = c.Close()
			return
		}
		m.acceptPaths(p, h.Node, bufConn{Conn: c, r: br}, line)
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	if err != nil {
		_ = c.Close()
		return
	}
	tp, err := tunnel.Server(bufConn{Conn: c, r: br}, m.serverConfig())
	if err != nil {
		m.cfg.Log.Info("relayed handshake failed", "from", h.Node, "via", p.Name, "err", err)
		return
	}
	if tp.Name != h.Node {
		m.cfg.Log.Warn("relayed node gave another name", "said", h.Node, "is", tp.Name)
		_ = tp.Close()
		return
	}
	m.attach(m.ctx, tp, PathRelay, p.Name, nil)
}

// opName is an op, or an RPC's method, for errors.
func opName(h wire.Header) string {
	if h.Op == wire.OpRPC {
		return h.Op + " " + h.Method
	}
	return h.Op
}
