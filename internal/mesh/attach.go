package mesh

import (
	"context"
	"slices"
	"time"

	"displacer.sh/displacer/internal/tunnel"
)

// attach adds a session to its node's link, serves it until it ends, then
// removes it. It returns at once. A session whose certificate isn't the
// one its name stands for here is closed instead (see nameFreeLocked).
//
// A node that connected in may have no link yet (a controller, member or
// peer), so attach makes one. When a link has another certificate than the
// session's, the link takes the session's certificate and kind.
// nameFreeLocked allows that only for a link with no certificate, or for a
// node that connected in and is back with a new one after its old sessions
// ended. When the last session of a transient
// kind ends, its link is forgotten.
//
// ctx is the session's reason to exist: the maintain that dialed it, or
// the mesh for one that came in. Once it ends, or the mesh closes, the
// session is closed instead, so a link removed while its handshake ran
// doesn't come back. attach reports whether it attached p.
func (m *Mesh) attach(ctx context.Context, p *tunnel.Peer, path Path, via string, onEnd func()) bool {
	return m.attachWith(ctx, p, path, via, nil, onEnd)
}

// attachWith is attach for a session that may run over the path layer, pl.
func (m *Mesh) attachWith(ctx context.Context, p *tunnel.Peer, path Path, via string, pl *pathLink, onEnd func()) bool {
	refuse := func(err error) bool {
		m.cfg.Log.Warn("refused session", "node", p.Name, "err", err)
		_ = p.Close()
		if onEnd != nil {
			onEnd()
		}
		return false
	}
	m.mu.Lock()
	if ctx.Err() != nil || m.ctx.Err() != nil {
		m.mu.Unlock()
		return refuse(errClosed)
	}
	if err := m.nameFreeLocked(p.Name, p.Fingerprint); err != nil {
		m.mu.Unlock()
		return refuse(err)
	}
	l := m.links[p.Name]
	if l != nil && l.spec.Fingerprint != p.Fingerprint {
		l.spec.Fingerprint, l.spec.Kind = p.Fingerprint, p.Auth.Kind
	}
	if l == nil {
		l = &link{spec: LinkSpec{Name: p.Name, Kind: p.Auth.Kind, Fingerprint: p.Fingerprint}, downSince: time.Now()}
		m.links[p.Name] = l
	}
	s := &session{peer: p, path: path, via: via, since: time.Now(), pl: pl}
	l.sessions = append(l.sessions, s)
	l.last = p
	l.sortSessions()
	m.notifyLocked(l)
	if path == PathP2P && pl == nil {
		m.goTrackedLocked(func() { m.watchQuiet(p.Name, s) })
	}
	if pl != nil {
		m.goTrackedLocked(func() { m.watchPathless(pl, p) })
	}
	m.goTrackedLocked(func() {
		defer func() {
			if onEnd != nil {
				onEnd()
			}
		}()
		stop := context.AfterFunc(m.ctx, func() { _ = p.Close() })
		defer stop()
		p.Serve(m.handle)
		m.mu.Lock()
		if cur := m.links[p.Name]; cur != nil {
			cur.sessions = slices.DeleteFunc(cur.sessions, func(x *session) bool { return x == s })
			m.notifyLocked(cur)
			if transient(cur.spec.Kind) && len(cur.sessions) == 0 {
				delete(m.links, p.Name)
			}
		}
		m.mu.Unlock()
		m.cfg.Log.Info("link session closed", "node", p.Name, "path", path)
	})
	m.mu.Unlock()
	m.cfg.Log.Info("link up", "node", p.Name, "path", path, "via", via)
	return true
}

// notifyLocked wakes waiters and reports the link's state to
// Config.OnChange. m.mu is held.
func (m *Mesh) notifyLocked(l *link) {
	l.markState(time.Now())
	close(m.changed)
	m.changed = make(chan struct{})
	if m.cfg.OnChange != nil {
		m.cfg.OnChange(l.info())
	}
}

// changes returns a channel closed on the next session change.
func (m *Mesh) changes() <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.changed
}
