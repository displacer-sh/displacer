package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"displacer.sh/displacer/internal/wire"
)

// Runner is a node that runs a command in a service and streams what it
// prints (displacer run). The nodes the daemon makes are Runners; a node
// that isn't can't run commands this way.
type Runner interface {
	Run(ctx context.Context, p wire.RunParams, stdout, stderr io.Writer) (int, error)
}

// RunRequest is a command to run in one of the instance's services.
type RunRequest struct {
	Service string   `json:"service"`
	Cmd     []string `json:"cmd"`
	Env     []string `json:"env,omitempty"` // KEY=VALUE, added to the container's own
	Dir     string   `json:"dir,omitempty"` // the working directory in the container
	TTY     bool     `json:"tty,omitempty"`
	Cols    int      `json:"cols,omitempty"`
	Rows    int      `json:"rows,omitempty"`
}

// Run runs a command in svc's container wherever it runs, copying what it
// prints to stdout and stderr, and returns its exit status. A service the
// worktree hasn't forked runs in its base's container.
func (c *Controller) Run(ctx context.Context, req RunRequest, stdout, stderr io.Writer) (int, error) {
	svc := req.Service
	if c.proj.Services[svc] == nil {
		return 0, fmt.Errorf("unknown service %q", svc)
	}
	if len(req.Cmd) == 0 {
		return 0, errors.New("no command to run")
	}
	if !c.forked(svc) {
		return c.base.Run(ctx, req, stdout, stderr)
	}
	n := c.nodeFor(c.placementOf(svc))
	r, ok := n.(Runner)
	if !ok {
		return 0, fmt.Errorf("node %s can't run commands", n.Name())
	}
	src, synced := c.remoteSource(svc)
	if synced {
		if err := c.syncSources(ctx, svc, src); err != nil {
			return 0, err
		}
	}
	code, err := r.Run(ctx, wire.RunParams{Project: c.id, Service: svc, Cmd: req.Cmd, Env: req.Env,
		Dir: req.Dir, TTY: req.TTY, Cols: req.Cols, Rows: req.Rows}, stdout, stderr)
	if synced && ctx.Err() == nil {
		if rerr := c.returnSources(ctx, svc, src, stderr); rerr != nil && err == nil {
			_, _ = fmt.Fprintf(stderr, "displacer: %v\n", rerr)
		}
	}
	return code, err
}

// Run runs a command in a service on this machine.
func (l LocalNode) Run(ctx context.Context, p wire.RunParams, stdout, stderr io.Writer) (int, error) {
	return l.RT.Run(ctx, p, stdout, stderr)
}

// Run runs a command in a service on the agent (wire.OpRun). An agent
// without the feature is a wire.FeatureError.
func (r *RemoteNode) Run(ctx context.Context, p wire.RunParams, stdout, stderr io.Writer) (int, error) {
	pr, err := r.get()
	if err != nil {
		return 0, err
	}
	if err := r.need(pr, wire.FeatRun); err != nil {
		return 0, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	c, err := pr.OpenAndWait(ctx, wire.Header{Op: wire.OpRun, Params: b})
	if err != nil {
		return 0, err
	}
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	code, err := readRun(c, stdout, stderr)
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err != nil {
		return 0, fmt.Errorf("node %s: %w", r.name, err)
	}
	return code, nil
}

// readRun copies RunOutput lines from r to stdout and stderr until the one
// marked Done, and returns the exit status it carries.
func readRun(r io.Reader, stdout, stderr io.Writer) (int, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		var o wire.RunOutput
		if err := json.Unmarshal(sc.Bytes(), &o); err != nil {
			return 0, fmt.Errorf("run output: %w", err)
		}
		if len(o.Stdout) > 0 {
			if _, err := stdout.Write(o.Stdout); err != nil {
				return 0, err
			}
		}
		if len(o.Stderr) > 0 {
			if _, err := stderr.Write(o.Stderr); err != nil {
				return 0, err
			}
		}
		if o.Done {
			if o.Error != "" {
				return 0, errors.New(o.Error)
			}
			return o.Exit, nil
		}
	}
	if err := sc.Err(); err != nil {
		return 0, fmt.Errorf("%w: %v", ErrLogCut, err)
	}
	return 0, errors.New("the link dropped before the command ended")
}
