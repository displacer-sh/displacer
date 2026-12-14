package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// logWriteWait is how long one log record may wait for the reader to take
// it before the stream counts as stuck and is closed.
const logWriteWait = 30 * time.Second

// errNoLog is agent logs asked of a node that keeps none.
var errNoLog = errors.New("this node keeps no log of its own to send")

// serveAgentLogs answers wire.OpAgentLogs on stream c: a Response line,
// then the records asked for. It ends when the backlog is sent (without
// Follow), when the caller closes the stream or the session ends, or when
// the runtime cuts the stream. Only a person's device may ask: another
// machine never reads an agent's log.
func (r *Runtime) serveAgentLogs(ctx context.Context, person string, h wire.Header, c net.Conn) {
	p, err := r.agentLogsParams(person, h.Params)
	if err != nil {
		tunnel.Reply(c, nil, err)
		_ = c.Close()
		return
	}
	tunnel.Reply(c, nil, nil)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	// The caller sends nothing more: a read ends when it closes the stream
	// or the session drops, and that ends a follow.
	wg.Go(func() {
		_, _ = io.Copy(io.Discard, c)
		cancel()
	})
	emit := func(rec wire.LogRecord) error {
		_ = c.SetWriteDeadline(time.Now().Add(logWriteWait))
		return wire.WriteJSONLine(c, rec)
	}
	_ = r.opts.AgentLogs(ctx, p, emit)
	_ = c.SetReadDeadline(time.Now()) // unblocks the reader if the caller hasn't closed
	_ = c.Close()
	wg.Wait()
}

// agentLogsParams is what person asks for in params, or why they can't.
func (r *Runtime) agentLogsParams(person string, params json.RawMessage) (wire.AgentLogsParams, error) {
	var p wire.AgentLogsParams
	if r.opts.Owned && person == "" {
		return p, errors.New("agent logs: only a person's device may ask")
	}
	if r.opts.AgentLogs == nil {
		return p, errNoLog
	}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return p, err
		}
	}
	if p.Level != "" {
		var l slog.Level
		if err := l.UnmarshalText([]byte(strings.ToUpper(p.Level))); err != nil {
			return p, fmt.Errorf("agent logs: level %q: want debug, info, warn or error", p.Level)
		}
	}
	return p, nil
}
