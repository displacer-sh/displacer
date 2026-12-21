package dockerapi

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// ExecResult is what a command run in a container printed and how it ended.
type ExecResult = engine.ExecResult

// ContainerExec runs cmd in a running container, without a TTY or stdin,
// and waits for it to finish. A non-zero exit isn't an error: the caller
// reads ExitCode. If ctx ends first, closing the connection ends the
// output copy before it returns.
func (c *Client) ContainerExec(ctx context.Context, id string, cmd, env []string) (ExecResult, error) {
	cr, err := c.api.ExecCreate(ctx, id, client.ExecCreateOptions{
		Cmd: cmd, Env: env, AttachStdout: true, AttachStderr: true,
	})
	if err != nil {
		return ExecResult{}, wrap(err)
	}
	att, err := c.api.ExecAttach(ctx, cr.ID, client.ExecAttachOptions{})
	if err != nil {
		return ExecResult{}, wrap(err)
	}
	defer att.Close()
	var stdout, stderr bytes.Buffer
	done := make(chan error, 1)
	go func() {
		_, err := stdcopy.StdCopy(&stdout, &stderr, att.Reader)
		done <- err
	}()
	select {
	case err = <-done:
	case <-ctx.Done():
		att.Close()
		err = <-done
	}
	if ctx.Err() != nil {
		return ExecResult{}, ctx.Err()
	}
	if err != nil {
		return ExecResult{}, fmt.Errorf("exec output: %w", err)
	}
	ins, err := c.api.ExecInspect(ctx, cr.ID, client.ExecInspectOptions{})
	if err != nil {
		return ExecResult{}, wrap(err)
	}
	return ExecResult{ExitCode: ins.ExitCode, Stdout: stdout.String(), Stderr: stderr.String()}, nil
}

// ContainerExecStream runs cmd in a running container like ContainerExec,
// but feeds it stdin (when not nil) and copies its stdout to stdout as it
// runs, for output too large to hold. Stderr is kept, at most 64 KiB of
// it, for the error. A non-zero exit is an error.
func (c *Client) ContainerExecStream(ctx context.Context, id string, cmd, env []string, stdin io.Reader, stdout io.Writer) error {
	cr, err := c.api.ExecCreate(ctx, id, client.ExecCreateOptions{
		Cmd: cmd, Env: env, AttachStdin: stdin != nil, AttachStdout: true, AttachStderr: true,
	})
	if err != nil {
		return wrap(err)
	}
	att, err := c.api.ExecAttach(ctx, cr.ID, client.ExecAttachOptions{})
	if err != nil {
		return wrap(err)
	}
	defer att.Close()
	stop := context.AfterFunc(ctx, att.Close)
	defer stop()
	in := make(chan error, 1)
	if stdin != nil {
		go func() {
			_, err := io.Copy(att.Conn, stdin)
			_ = att.CloseWrite()
			in <- err
		}()
	} else {
		in <- nil
	}
	stderr := &capped{max: 64 << 10}
	_, err = stdcopy.StdCopy(stdout, stderr, att.Reader)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("exec output: %w", err)
	}
	ins, err := c.api.ExecInspect(ctx, cr.ID, client.ExecInspectOptions{})
	if err != nil {
		return wrap(err)
	}
	if ins.ExitCode != 0 {
		return fmt.Errorf("%s exited %d: %s", cmd[0], ins.ExitCode, strings.TrimSpace(stderr.String()))
	}
	if err := <-in; err != nil {
		return fmt.Errorf("exec input: %w", err)
	}
	return nil
}

// capped keeps the first max bytes written to it.
type capped struct {
	bytes.Buffer
	max int
}

// Write keeps what fits and reports all of p written, so a writer feeding
// it never fails.
func (w *capped) Write(p []byte) (int, error) {
	if room := w.max - w.Len(); room > 0 {
		w.Buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// ContainerExecAttach runs a.Cmd in a running container, copying its
// stdout and stderr to the writers as it prints, and returns its exit
// status. With a.TTY it runs on a terminal whose output all goes to
// stdout. Ending ctx stops the copy and the command runs on: Docker
// doesn't hang up on an exec whose stream closes, TTY or not (StopRun
// stops it).
func (c *Client) ContainerExecAttach(ctx context.Context, id string, a engine.Attach, stdout, stderr io.Writer) (int, error) {
	size := client.ConsoleSize{Height: uint(max(a.Rows, 0)), Width: uint(max(a.Cols, 0))}
	cr, err := c.api.ExecCreate(ctx, id, client.ExecCreateOptions{
		Cmd: a.Cmd, Env: a.Env, WorkingDir: a.Dir, TTY: a.TTY, ConsoleSize: size,
		AttachStdout: true, AttachStderr: true,
	})
	if err != nil {
		return 0, wrap(err)
	}
	att, err := c.api.ExecAttach(ctx, cr.ID, client.ExecAttachOptions{TTY: a.TTY, ConsoleSize: size})
	if err != nil {
		return 0, wrap(err)
	}
	defer att.Close()
	stop := context.AfterFunc(ctx, att.Close)
	defer stop()
	if a.TTY {
		_, err = io.Copy(stdout, att.Reader)
	} else {
		_, err = stdcopy.StdCopy(stdout, stderr, att.Reader)
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	if err != nil {
		return 0, fmt.Errorf("exec output: %w", err)
	}
	ins, err := c.api.ExecInspect(ctx, cr.ID, client.ExecInspectOptions{})
	if err != nil {
		return 0, wrap(err)
	}
	return ins.ExitCode, nil
}
