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

// RPC is a method this node answers besides the runtime's and the mesh's
// own, for the kinds of node listed in From. A hub's methods for its
// members are one example. Serve gets the caller, so it can decide by name
// and certificate too, and runs with a deadline of rpcTimeout.
type RPC struct {
	// From are the link kinds that may call it, such as KindMember.
	From  []string
	Serve func(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error)
}

// rpcTimeout bounds one extra RPC.
const rpcTimeout = 30 * time.Second

// extraRPC returns the RPC for h, if this node answers it for p.
func (m *Mesh) extraRPC(p *tunnel.Peer, h wire.Header) (RPC, bool) {
	if h.Op != wire.OpRPC {
		return RPC{}, false
	}
	r, ok := m.cfg.RPCs[h.Method]
	return r, ok && r.Serve != nil && slices.Contains(r.From, p.Auth.Kind)
}

// serveRPC answers one extra RPC on c.
func (m *Mesh) serveRPC(r RPC, p *tunnel.Peer, h wire.Header, c net.Conn) {
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(m.ctx, rpcTimeout)
	defer cancel()
	res, err := r.Serve(ctx, p, h.Params)
	tunnel.Reply(c, res, err)
}

// hasRPC reports whether this node answers h for p as an extra RPC.
func (m *Mesh) hasRPC(p *tunnel.Peer, h wire.Header) bool {
	_, ok := m.extraRPC(p, h)
	return ok
}
