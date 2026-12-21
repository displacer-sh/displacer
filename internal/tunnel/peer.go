package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Peer is an authenticated session with another node.
type Peer struct {
	// Name is the other node's name.
	Name string
	// Fingerprint is the other node's certificate fingerprint.
	Fingerprint string
	// Auth is why the other node was accepted. Only the server side sets
	// it, apart from STUN.
	Auth Auth
	// Version is what the other node said about its build in the
	// handshake; zero (Legacy) for a build from before versions.
	Version wire.Version
	// ReachedAs is the name the client dialed this node by, as it sent it
	// in the TLS handshake (SNI); only the server side sets it, and only
	// to a host name, never an IP. A client may send any name, so trust it
	// only as far as the client is trusted.
	ReachedAs string
	sess      session

	mu sync.Mutex
	// shown is what probing a legacy node showed (SetShown), and probed
	// whether it was probed.
	shown  []string
	probed bool
}

// Has reports whether the other node has feature f: it lists it, or, for
// a legacy node, probing showed it.
func (p *Peer) Has(f string) bool {
	if p.Version.Has(f) {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Contains(p.shown, f)
}

// Shown is what probing a legacy node showed, and whether it was probed.
func (p *Peer) Shown() ([]string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.shown), p.probed
}

// SetShown records what probing a legacy node showed, for the life of the
// session.
func (p *Peer) SetShown(features []string) {
	p.mu.Lock()
	p.shown, p.probed = slices.Clone(features), true
	p.mu.Unlock()
}

// RemoteAddr is where the other end of the session is: the other node for
// a direct or hole-punched link, the relay for a relayed one.
func (p *Peer) RemoteAddr() net.Addr { return p.sess.remote() }

// Open opens a stream that starts with h. The caller owns the stream.
func (p *Peer) Open(h wire.Header) (net.Conn, error) {
	st, err := p.sess.open()
	if err != nil {
		return nil, err
	}
	if err := wire.WriteJSONLine(st, h); err != nil {
		_ = st.Close()
		return nil, err
	}
	return st, nil
}

// OpenAndWait opens a stream and reads the other side's Response line,
// leaving the stream ready for raw bytes. It gives up when ctx ends, with
// ctx's cause.
func (p *Peer) OpenAndWait(ctx context.Context, h wire.Header) (net.Conn, error) {
	c, err := p.Open(h)
	if err != nil {
		return nil, err
	}
	_ = c.SetReadDeadline(deadline(ctx))
	stop := context.AfterFunc(ctx, func() { _ = c.SetReadDeadline(time.Now()) })
	var resp wire.Response
	err = wire.ReadJSONLine(c, &resp)
	if !stop() && err != nil {
		err = context.Cause(ctx)
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	_ = c.SetReadDeadline(time.Time{})
	if resp.Error != "" {
		_ = c.Close()
		return nil, errors.New(resp.Error)
	}
	return c, nil
}

// Dial opens a TCP connection to a service running on the peer. owner is
// whose project it is, for an agent dialing another agent; "" otherwise.
// A replica ctx asks for (wire.WithReplica) goes in the header.
func (p *Peer) Dial(ctx context.Context, owner, project, service string, port int) (net.Conn, error) {
	return p.OpenAndWait(ctx, wire.Header{Op: wire.OpDial, Owner: owner, Project: project, Service: service, Port: port,
		Replica: wire.ReplicaOf(ctx)})
}

// Call runs an RPC on the peer.
func (p *Peer) Call(ctx context.Context, method string, params, result any) error {
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	c, err := p.Open(wire.Header{Op: wire.OpRPC, Method: method, Params: b})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	return readResponse(ctx, c, result)
}

// Build streams a tar build context to the peer and builds it there.
func (p *Peer) Build(ctx context.Context, params wire.BuildParams, tarCtx io.Reader) error {
	return p.Send(ctx, wire.OpBuild, params, tarCtx, nil)
}

// Send opens an op's stream with params, writes body, and reads the
// peer's Response into result.
func (p *Peer) Send(ctx context.Context, op string, params any, body io.Reader, result any) error {
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	c, err := p.Open(wire.Header{Op: op, Params: b})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	if _, err := io.Copy(c, body); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	closeWrite(c)
	return readResponse(ctx, c, result)
}

// Receive opens an op's stream with params, copies the framed body the
// peer sends to w, and reads the Response after it into result.
func (p *Peer) Receive(ctx context.Context, op string, params any, w io.Writer, result any) error {
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	c, err := p.Open(wire.Header{Op: op, Params: b})
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	closeWrite(c)
	// A sender that fails part way still ends the body, then says why in
	// its Response: what was copied to w is then not to be used.
	if _, err := io.Copy(w, wire.Unframe(c)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	return readResponse(ctx, c, result)
}

// readResponse reads a Response line from c into result, or returns its
// error. ctx ending closes c, so a read that would hang returns.
func readResponse(ctx context.Context, c net.Conn, result any) error {
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	var resp wire.Response
	if err := wire.ReadJSONLine(c, &resp); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	if resp.Error != "" {
		return errors.New(resp.Error)
	}
	if result != nil && len(resp.Result) > 0 {
		return json.Unmarshal(resp.Result, result)
	}
	return nil
}

// Close ends the session and every stream in it.
func (p *Peer) Close() error { return p.sess.close() }

// Done is closed when the session ends.
func (p *Peer) Done() <-chan struct{} { return p.sess.done() }

// Streams is the number of open streams.
func (p *Peer) Streams() int { return p.sess.streams() }

// Quiet is how long the session has received nothing from the other node.
// Only a hole-punched (QUIC) session can tell; others report 0. Keepalives
// mean a live QUIC path is never quiet for much more than a second. Quiet
// is sampled when called, so it is as precise as the caller's polling.
func (p *Peer) Quiet() time.Duration { return p.sess.quiet() }

// ResetPathMTU makes a QUIC session start again from 1,280-byte packets
// and look for the largest size its new path carries. It does nothing on
// other sessions.
func (p *Peer) ResetPathMTU() {
	if q, ok := p.sess.(*quicSession); ok {
		q.c.ResetPathMTU()
	}
}

// ExportKey derives n bytes of keying material, under label, from a QUIC
// session's TLS session. Both ends get the same bytes, and nobody else can.
// A yamux session can't, and says so.
func (p *Peer) ExportKey(label string, n int) ([]byte, error) {
	q, ok := p.sess.(*quicSession)
	if !ok {
		return nil, errors.New("only a QUIC session exports keys")
	}
	return q.exportKey(label, n)
}

// Handler serves a stream opened by a peer. It owns the connection.
type Handler func(peer *Peer, h wire.Header, c net.Conn)

// Serve accepts streams from the peer until the session ends. Each stream
// gets its own goroutine, which reads its Header and calls h. A stream
// whose Header doesn't arrive within the handshake timeout is closed.
// Serve returns once the session has ended and every handler has
// returned.
func (p *Peer) Serve(h Handler) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		st, err := p.sess.accept()
		if err != nil {
			return
		}
		wg.Go(func() {
			var hdr wire.Header
			_ = st.SetReadDeadline(time.Now().Add(handshakeTimeout))
			if err := wire.ReadJSONLine(st, &hdr); err != nil {
				_ = st.Close()
				return
			}
			_ = st.SetReadDeadline(time.Time{})
			h(p, hdr, st)
		})
	}
}

// Reply writes a Response line: the error, or res as its result.
func Reply(c io.Writer, res any, err error) {
	var resp wire.Response
	if err != nil {
		resp.Error = err.Error()
	} else if res != nil {
		resp.Result, _ = json.Marshal(res)
	}
	_ = wire.WriteJSONLine(c, resp)
}

// Pipe copies both ways, half-closing each side as the other reaches EOF.
// Once both directions have finished it closes both connections. A side
// that fails, or that can't be half-closed, closes both at once.
func Pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		if _, err := io.Copy(dst, src); err != nil || !closeWrite(dst) {
			// A side that failed, or one that can't pass the EOF on,
			// ends both directions: the other copy would wait forever.
			_ = a.Close()
			_ = b.Close()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
	_ = a.Close()
	_ = b.Close()
}

// closeWrite half-closes c if it can, and reports whether it did: the
// other side reads EOF and may still send.
func closeWrite(c net.Conn) bool {
	cw, ok := c.(closeWriter)
	return ok && cw.CloseWrite() == nil
}
