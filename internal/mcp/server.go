package mcp

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"displacer.sh/displacer/internal/daemon"
)

// instructions is the server's guidance to the coding agent, sent once when
// the session starts. It tells the agent to use displacer's services rather
// than start its own, and which tools fit which situation.
const instructions = "displacer runs this project's compose services (databases, caches, APIs) on this machine " +
	"or on container servers, at addresses that never change, so don't start your own copies or run " +
	"`docker compose up`. Before running a dev server or tests, call displacer_status and source the env file " +
	"it names. Say what you are about to do rather than choosing machines: displacer_need(service, edit|debug|loadtest) " +
	"places a service for it and displacer_done puts it back. In a git worktree, give every call the directory you " +
	"are working in, so it acts on your worktree and not the shared base; displacer_sync runs your branch's " +
	"code. displacer_advice lists what displacer would move and why (data stores and heavy services off this " +
	"machine, forks your branch no longer needs); displacer_apply does it. Use displacer_shift only when the " +
	"user names a machine."

// Serve runs the MCP server over in and out against the daemon behind cl
// until the client disconnects or ctx ends. projectDir picks the project: the
// running project whose directory contains it. Once the client has said
// who it is, the server lists it with the daemon as a coding agent under
// the name it gave (a [daemon.CodingAgent]) for as long as the session
// lasts, and reports each tool call against that listing.
func Serve(ctx context.Context, cl *daemon.Client, in io.Reader, out io.Writer, projectDir, version string) error {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	calls := &callLog{cl: cl}
	s := newServer(cl, projectDir, version, func(ci *mcp.Implementation) {
		dir, _ := filepath.Abs(projectDir)
		a := daemon.CodingAgent{Client: ci.Name, Title: ci.Title, Version: ci.Version, Dir: dir, PID: os.Getpid()}
		wg.Go(func() { attach(ctx, cl, a, calls.attached) })
	})
	s.AddReceivingMiddleware(calls.middleware)
	return s.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(in), Writer: nopWriteCloser{out}})
}

// newServer builds the server with every tool. If initialized isn't nil,
// it's called once with the client's own description as soon as the
// session knows it. That's after initialize in the legacy protocol, and on
// the first request in the 2026-07-28 protocol, which sends the
// description with every request and has no initialize.
func newServer(cl *daemon.Client, projectDir, version string, initialized func(*mcp.Implementation)) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "displacer", Version: version}, &mcp.ServerOptions{Instructions: instructions})
	if initialized != nil {
		var once sync.Once
		s.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
			return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
				res, err := next(ctx, method, req)
				if ss, ok := req.GetSession().(*mcp.ServerSession); ok {
					if p := ss.InitializeParams(); p != nil && p.ClientInfo != nil && p.ClientInfo.Name != "" {
						once.Do(func() { initialized(p.ClientInfo) })
					}
				}
				return res, err
			}
		})
	}
	addTools(s, tools{cl: cl, dir: projectDir})
	return s
}

// nopWriteCloser keeps the SDK from closing the caller's writer (stdout).
type nopWriteCloser struct{ io.Writer }

// Close does nothing.
func (nopWriteCloser) Close() error { return nil }

// attach keeps a listed with the daemon until ctx ends and attaches again
// after the daemon restarts. It's best effort. While the daemon is down, or
// is too old to keep a list, it waits and tries again, backing off to a
// minute between tries.
func attach(ctx context.Context, cl *daemon.Client, a daemon.CodingAgent, attached func(id int)) {
	wait := time.Second
	for {
		_ = cl.AttachCoding(ctx, a, func(id int) { wait = time.Second; attached(id) })
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, time.Minute)
	}
}
