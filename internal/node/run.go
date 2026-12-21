package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// runWriteWait is how long one line of a command's output may wait for
// the reader to take it before the stream counts as stuck.
const runWriteWait = 30 * time.Second

// Run runs a command in a service's real container on this node, copying
// what it prints to stdout and stderr as it prints, and returns its exit
// status (displacer run). A sleeping service is woken first. It needs an
// engine that streams a command's output (engine.Attacher).
func (r *Runtime) Run(ctx context.Context, p wire.RunParams, stdout, stderr io.Writer) (int, error) {
	if len(p.Cmd) == 0 {
		return 0, errors.New("run: no command")
	}
	if b, ok := r.boundBase(p.Project, p.Service); ok {
		return 0, errTeamBase(p.Service, b)
	}
	if srv, ok := r.bound(p.Project, p.Service); ok {
		return 0, errShared(p.Service, srv)
	}
	at, ok := r.Engine.(engine.Attacher)
	if !ok {
		return 0, fmt.Errorf("run: node %s's engine can't stream a command's output", r.Name)
	}
	err := r.ensureAwake(ctx, p.Project, p.Service, map[string]bool{})
	if errors.Is(err, engine.ErrNotFound) {
		return 0, fmt.Errorf("%s is not running on node %s", p.Service, r.Name)
	}
	if err != nil {
		return 0, err
	}
	code, err := at.Attach(ctx, r.containerName(p.Project, p.Service, "service"), engine.Attach{
		Cmd: p.Cmd, Env: p.Env, Dir: p.Dir, TTY: p.TTY, Cols: p.Cols, Rows: p.Rows}, stdout, stderr)
	if ctx.Err() != nil && err != nil && err != ctx.Err() {
		// Its caller is gone and won't see this: a cancelled run that
		// couldn't be stopped is the operator's to know about.
		r.opts.Log.Warn("cancelled run", "project", p.Project, "service", p.Service, "err", err)
	}
	if errors.Is(err, engine.ErrNotFound) {
		return 0, fmt.Errorf("%s is not running on node %s", p.Service, r.Name)
	}
	return code, err
}

// serveRun answers wire.OpRun on stream c for owner: a Response line, then
// the command's output as RunOutput lines, the last marked Done. Closing
// the stream from the far end cancels the run.
func (r *Runtime) serveRun(ctx context.Context, owner string, h wire.Header, c net.Conn) {
	var p wire.RunParams
	if err := json.Unmarshal(h.Params, &p); err != nil {
		tunnel.Reply(c, nil, err)
		_ = c.Close()
		return
	}
	p.Project = r.scope(owner, p.Project)
	tunnel.Reply(c, nil, nil)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	// The caller sends nothing more: a read ends when it closes the stream
	// or the session drops, and that cancels the run.
	wg.Go(func() {
		_, _ = io.Copy(io.Discard, c)
		cancel()
	})
	out := &runLines{c: c}
	code, err := r.Run(ctx, p, out.writer(false), out.writer(true))
	end := wire.RunOutput{Done: true, Exit: code}
	if err != nil {
		end = wire.RunOutput{Done: true, Error: err.Error()}
	}
	_ = out.send(end)
	_ = c.SetReadDeadline(time.Now()) // unblocks the reader if the caller hasn't closed
	_ = c.Close()
	wg.Wait()
}

// runLines writes a command's output to a stream as RunOutput lines, one
// writer at a time.
type runLines struct {
	mu sync.Mutex
	c  net.Conn
}

func (l *runLines) send(o wire.RunOutput) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.c.SetWriteDeadline(time.Now().Add(runWriteWait))
	return wire.WriteJSONLine(l.c, o)
}

// writer is an io.Writer whose writes go out as stdout or stderr lines.
func (l *runLines) writer(stderr bool) io.Writer {
	return writerFunc(func(b []byte) (int, error) {
		o := wire.RunOutput{Stdout: b}
		if stderr {
			o = wire.RunOutput{Stderr: b}
		}
		if err := l.send(o); err != nil {
			return 0, err
		}
		return len(b), nil
	})
}

// writerFunc is a func as an io.Writer.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }
