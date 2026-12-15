package mesh

import (
	"context"
	"errors"
	"net"
	"slices"
	"sort"
	"time"

	"displacer.sh/displacer/internal/tunnel"
)

// A hole-punched path that dies (a Wi-Fi change, a NAT mapping dropped, UDP
// blocked) goes silent: QUIC closes it after its idle timeout, and until
// then every new stream would wait on it. QUIC's keepalives mean a live
// path hears from the other node about once a second, so a session that
// has heard nothing for quietAfter ranks behind the link's relayed standby
// and new streams take the relay. Streams already open on the quiet path
// stay there. If the path hears again it is best again, so a short outage
// costs nothing; if not, QUIC closes it.
const (
	// quietAfter is how long a hole-punched session may hear nothing
	// before new streams avoid it: two missed keepalives.
	quietAfter = 2 * time.Second
	// quietCheck is how often watchQuiet samples a session.
	quietCheck = 250 * time.Millisecond
	// quietPenalty ranks a quiet session after every path that isn't.
	quietPenalty = 10
)

// watchQuiet marks s, a hole-punched session to node, quiet or not as it
// stops and starts hearing from the other node, and re-ranks the link's
// sessions when that changes. It returns when the session or the mesh
// ends.
func (m *Mesh) watchQuiet(node string, s *session) {
	t := time.NewTicker(quietCheck)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-s.peer.Done():
			return
		case <-m.ctx.Done():
			return
		}
		q := s.peer.Quiet() >= quietAfter
		m.mu.Lock()
		l := m.links[node]
		if l == nil || !slices.Contains(l.sessions, s) {
			m.mu.Unlock()
			return
		}
		if q == s.quiet {
			m.mu.Unlock()
			continue
		}
		s.quiet = q
		l.sortSessions()
		m.notifyLocked(l)
		m.mu.Unlock()
		if q {
			m.cfg.Log.Info("hole-punched path quiet; new streams go another way", "node", node, "quiet_for", quietAfter)
		} else {
			m.cfg.Log.Info("hole-punched path heard again", "node", node)
		}
	}
}

// sortSessions orders the link's sessions best first. Mesh.mu is held.
func (l *link) sortSessions() {
	sort.SliceStable(l.sessions, func(i, j int) bool { return l.sessions[i].rank() < l.sessions[j].rank() })
}

// standbyLocked is the relayed session a link keeps while a better path
// carries it: the first relayed session after the best, or nil when the
// best is itself relayed. Mesh.mu is held.
func (l *link) standbyLocked() *session {
	if len(l.sessions) == 0 || l.sessions[0].path == PathRelay {
		return nil
	}
	for _, s := range l.sessions[1:] {
		if s.path == PathRelay {
			return s
		}
	}
	return nil
}

// hasPath reports whether any of the link's sessions runs over path.
// Mesh.mu is held.
func (l *link) hasPath(path Path) bool {
	return slices.ContainsFunc(l.sessions, func(s *session) bool { return s.path == path })
}

// errQuiet is a dial given up because its hole-punched path went quiet.
var errQuiet = errors.New("hole-punched path went quiet")

// DialOn opens a connection to a service over p, a session of this mesh.
// A dial still waiting for its answer when p is a hole-punched session
// that goes quiet is tried again on the link's new best session. Nothing
// has been sent on the connection yet, so the caller only sees it take
// longer.
func (m *Mesh) DialOn(ctx context.Context, p *tunnel.Peer, owner, project, service string, port int) (net.Conn, error) {
	c, err := m.dialUnlessQuiet(ctx, p, owner, project, service, port)
	if !errors.Is(err, errQuiet) {
		return c, err
	}
	next, perr := m.Peer(p.Name)
	if perr != nil {
		return nil, perr
	}
	return next.Dial(ctx, owner, project, service, port)
}

// dialUnlessQuiet dials a service over p, and gives up with errQuiet if p
// is a hole-punched session that goes quiet before the answer comes.
func (m *Mesh) dialUnlessQuiet(ctx context.Context, p *tunnel.Peer, owner, project, service string, port int) (net.Conn, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if s := m.punchedSession(p); s != nil {
		done := make(chan struct{})
		stop := make(chan struct{})
		go func() {
			defer close(done)
			if m.waitQuiet(s, stop) {
				cancel(errQuiet)
			}
		}()
		defer func() { close(stop); <-done }()
	}
	return p.Dial(ctx, owner, project, service, port)
}

// punchedSession is p's session if it is a hole-punched one this mesh
// holds, else nil.
func (m *Mesh) punchedSession(p *tunnel.Peer) *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.links[p.Name]; l != nil {
		for _, s := range l.sessions {
			if s.peer == p && s.path == PathP2P {
				return s
			}
		}
	}
	return nil
}

// waitQuiet waits until s is quiet, and reports whether it was, or until
// stop is closed or s ends.
func (m *Mesh) waitQuiet(s *session, stop <-chan struct{}) bool {
	for {
		m.mu.Lock()
		q, ch := s.quiet, m.changed
		m.mu.Unlock()
		if q {
			return true
		}
		select {
		case <-ch:
		case <-stop:
			return false
		case <-s.peer.Done():
			return false
		}
	}
}
