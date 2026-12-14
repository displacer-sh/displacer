package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

// callLog reports each tool call to the daemon, under the ID the daemon
// gave this session when it attached, so the app's Activity view can show
// the session's calls. It's best effort. Before the session is attached,
// or with a daemon too old to give an ID, calls go unreported.
type callLog struct {
	cl *daemon.Client
	id atomic.Int64
}

// recordTimeout bounds a report: it runs before the call's result goes back.
const recordTimeout = 2 * time.Second

// attached records the ID the daemon gave this session.
func (l *callLog) attached(id int) { l.id.Store(int64(id)) }

// middleware times each tools/call and reports it. Arguments that don't
// decode are left out of the report, and a failed report is dropped: the
// call's own result matters more than its record.
func (l *callLog) middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		r, ok := req.(*mcp.CallToolRequest)
		if method != "tools/call" || !ok || r.Params == nil {
			return next(ctx, method, req)
		}
		t0 := time.Now()
		res, err := next(ctx, method, req)
		if id := int(l.id.Load()); id > 0 {
			c := controller.Call{Tool: r.Params.Name, Ms: time.Since(t0).Milliseconds()}
			_ = json.Unmarshal(r.Params.Arguments, &c.Args)
			c.Result, c.Error = outcome(res, err)
			rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
			_ = l.cl.RecordCodingCall(rctx, id, c)
			cancel()
		}
		return res, err
	}
}

// outcome is a call's result text, or its error.
func outcome(res mcp.Result, err error) (result, errText string) {
	if err != nil {
		return "", err.Error()
	}
	tr, ok := res.(*mcp.CallToolResult)
	if !ok || tr == nil {
		return "", ""
	}
	var b strings.Builder
	for _, c := range tr.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			b.WriteString(t.Text)
		}
	}
	if tr.IsError {
		return "", b.String()
	}
	return b.String(), ""
}
