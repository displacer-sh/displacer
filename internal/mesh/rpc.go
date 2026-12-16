package mesh

import (
	"context"
	"encoding/json"
	"io"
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
	// ServeMesh, if set, is called in place of Serve with this node's
	// mesh, for a method that reports on the mesh itself, such as a hub's
	// status. A build's RPCs are made before its mesh, so it's passed in.
	ServeMesh func(ctx context.Context, m *Mesh, p *tunnel.Peer, params json.RawMessage) (any, error)
	// Timeout bounds one call; 0 is rpcTimeout.
	Timeout time.Duration
}

// rpcTimeout bounds one extra RPC unless it sets its own.
const rpcTimeout = 30 * time.Second

// AfterReply is a result with something to do once the caller has read
// it, such as restarting the process: closing at once could drop the
// reply before it's delivered. Serve returns it in place of the result.
type AfterReply struct {
	Result any
	Then   func()
}

// replyReadWait is how long an AfterReply waits for the caller to close
// the stream once it has read the reply.
const replyReadWait = 10 * time.Second

// extraRPC returns the RPC for h, if this node answers it for p.
func (m *Mesh) extraRPC(p *tunnel.Peer, h wire.Header) (RPC, bool) {
	if h.Op != wire.OpRPC {
		return RPC{}, false
	}
	r, ok := m.cfg.RPCs[h.Method]
	return r, ok && (r.Serve != nil || r.ServeMesh != nil) && slices.Contains(r.From, p.Auth.Kind)
}

// serveRPC answers one extra RPC on c.
func (m *Mesh) serveRPC(r RPC, p *tunnel.Peer, h wire.Header, c net.Conn) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = rpcTimeout
	}
	ctx, cancel := context.WithTimeout(m.ctx, timeout)
	defer cancel()
	var res any
	var err error
	if r.ServeMesh != nil {
		res, err = r.ServeMesh(ctx, m, p, h.Params)
	} else {
		res, err = r.Serve(ctx, p, h.Params)
	}
	after, ok := res.(AfterReply)
	if !ok {
		tunnel.Reply(c, res, err)
		_ = c.Close()
		return
	}
	tunnel.Reply(c, after.Result, err)
	_ = c.SetReadDeadline(time.Now().Add(replyReadWait))
	_, _ = io.Copy(io.Discard, c)
	_ = c.Close()
	if after.Then != nil {
		after.Then()
	}
}

// hasRPC reports whether this node answers h for p as an extra RPC.
func (m *Mesh) hasRPC(p *tunnel.Peer, h wire.Header) bool {
	_, ok := m.extraRPC(p, h)
	return ok
}
