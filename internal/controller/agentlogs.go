package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"

	"displacer.sh/displacer/internal/wire"
)

// ErrLogCut is a log stream that ended before the agent said its backlog
// was done, or a follow whose session ended.
var ErrLogCut = errors.New("the link to the agent dropped")

// OpenAgentLogs opens a stream of the agent's own log (wire.OpAgentLogs)
// for ReadLogs. The agent's refusal comes back here as an error, and an
// agent without the feature is a wire.FeatureError, as from callFor.
func (r *RemoteNode) OpenAgentLogs(ctx context.Context, p wire.AgentLogsParams) (net.Conn, error) {
	pr, err := r.get()
	if err != nil {
		return nil, err
	}
	if err := r.need(pr, wire.FeatAgentLogs); err != nil {
		return nil, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return pr.OpenAndWait(ctx, wire.Header{Op: wire.OpAgentLogs, Params: b})
}

// ReadLogs reads LogRecord lines from c, calling fn for each, the End
// marker included, and closes c. It returns nil once the backlog is read
// (without follow) or when ctx ends, ErrLogCut when the stream ends any
// other way, and fn's first error.
func ReadLogs(ctx context.Context, c net.Conn, follow bool, fn func(wire.LogRecord) error) error {
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var rec wire.LogRecord
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			return fmt.Errorf("agent log: %w", err)
		}
		if err := fn(rec); err != nil {
			return err
		}
		if rec.End && !follow {
			return nil
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: %v", ErrLogCut, err)
	}
	return ErrLogCut
}
