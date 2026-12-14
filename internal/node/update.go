package node

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// AdminOnly is the capability of an op only a team's owners and admins
// may ask for: updating the machine's displacer (wire.MUpdate) and
// reading its own log (wire.OpAgentLogs). It isn't a policy capability,
// so no grant can give it to anyone else.
const AdminOnly = "admin"

// errNoChannel is an update asked of a node with no release channel.
var errNoChannel = errors.New("this agent has no release channel: set DISPLACER_UPDATE_URL in its settings (/etc/displacer/agent.env under systemd) and restart it")

// serveUpdate answers wire.MUpdate on stream c, then runs what the update
// leaves to do once the reply is out (restarting into a new build). Only
// a person's device may ask: on an agent another machine never updates
// it.
func (r *Runtime) serveUpdate(ctx context.Context, person string, h wire.Header, c net.Conn) {
	res, then, err := r.update(ctx, person, h.Params)
	tunnel.Reply(c, res, err)
	if then != nil {
		// Closing the session at once can drop a reply not yet delivered
		// (QUIC discards it), so wait for the caller to close the stream
		// once it has read the reply.
		_ = c.SetReadDeadline(time.Now().Add(replyReadWait))
		_, _ = io.Copy(io.Discard, c)
	}
	_ = c.Close()
	if then != nil {
		then()
	}
}

// replyReadWait is how long an update that restarts the agent waits for
// the caller to read its reply.
const replyReadWait = 10 * time.Second

// update runs the update person asked for, and returns what's left to do
// once the reply is out.
func (r *Runtime) update(ctx context.Context, person string, params json.RawMessage) (wire.UpdateResult, func(), error) {
	if r.opts.Owned && person == "" {
		return wire.UpdateResult{}, nil, errors.New("update: only a person's device may ask")
	}
	if r.opts.Update == nil {
		return wire.UpdateResult{}, nil, errNoChannel
	}
	var p wire.UpdateParams
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return wire.UpdateResult{}, nil, err
		}
	}
	return r.opts.Update(ctx, p)
}

// releaseStatus is what this node's channel offered at its last check.
func (r *Runtime) releaseStatus() *wire.ReleaseStatus {
	if r.opts.Release == nil {
		return nil
	}
	return r.opts.Release()
}
