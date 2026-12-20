package mesh

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

const (
	// p2pRetry is how often a relayed link tries to punch through again.
	p2pRetry = 2 * time.Minute
	// drainCheck is how often maintain looks for an idle, superseded
	// session to close.
	drainCheck = 5 * time.Second
	// dialTimeout bounds one TCP dial and handshake.
	dialTimeout = 10 * time.Second
	// relayTimeout bounds opening a relayed stream, and the handshake
	// through it.
	relayTimeout = 15 * time.Second
	// maxBackoff caps the wait between tries to reach a node.
	maxBackoff = 15 * time.Second
)

// maintain keeps a link this node dials connected, upgrades a relayed link
// to a hole-punched one, and closes superseded sessions once idle. It runs
// until ctx ends.
//
// While the link is down it retries with backoff, logging a failure at
// Info only when the reasons change. It takes the change channel before
// connecting, so a link that comes up meanwhile (the hub a relay needs, at
// startup) ends the wait at once.
func (m *Mesh) maintain(ctx context.Context, name string) {
	backoff := time.Second
	for ctx.Err() == nil {
		spec, best, idle, tryP2P, standby := m.linkState(name)
		if best == nil {
			changed := m.changes()
			if as, err := m.connect(ctx, spec); err != nil {
				if m.recordAttempts(name, as) {
					m.cfg.Log.Info("can't reach node", "node", name, "err", err, "retry_in", backoff)
				} else {
					m.cfg.Log.Debug("link connect failed", "node", name, "err", err, "retry_in", backoff)
				}
				select {
				case <-time.After(backoff):
				case <-changed:
				case <-ctx.Done():
				}
				backoff = min(backoff*2, maxBackoff)
			} else {
				backoff = time.Second
			}
			continue
		}
		for _, s := range idle {
			m.cfg.Log.Info("closing superseded session", "node", name, "path", s.path)
			_ = s.peer.Close()
		}
		if tryP2P {
			var err error
			msg := "hole punching failed; staying relayed"
			if m.linkQUIC(best.peer) {
				err, msg = m.pathUpgrade(ctx, spec, best), "couldn't move the link to the path layer; staying relayed"
			} else {
				err = m.upgrade(ctx, spec, best.peer)
			}
			if m.p2pTried(name, err) {
				m.cfg.Log.Info(msg, "node", name, "err", err)
			} else if err != nil {
				m.cfg.Log.Debug(msg, "node", name, "err", err)
			}
			continue
		}
		if best.pl != nil && best.pl.opener && !best.pl.ps.Relayed() && len(spec.Relays) > 0 {
			if err := m.reattach(ctx, spec, best.pl); err != nil {
				m.cfg.Log.Debug("couldn't open the link's relayed path again", "node", name, "err", err)
			}
		}
		if standby {
			if _, err := m.connectRelayed(ctx, spec, m.clientConfig(spec)); err != nil {
				m.cfg.Log.Debug("no relayed standby", "node", name, "err", err)
			}
		}
		select {
		case <-m.changes():
		case <-time.After(drainCheck):
		case <-ctx.Done():
		}
	}
}

// linkState is what maintain needs to know about a link, read under the
// lock: its spec, its best session, the worse sessions with no open
// streams, whether it's time to try hole punching again, and whether it
// needs a relayed standby.
//
// A hole-punched link keeps one relayed session as a standby
// (standbyLocked), so new streams move to it at once when the punched path
// goes quiet. Every other superseded session closes once its streams
// finish.
func (m *Mesh) linkState(name string) (spec LinkSpec, best *session, idle []*session, tryP2P, standby bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.links[name]
	if l == nil || len(l.sessions) == 0 {
		if l != nil {
			spec = l.spec
		}
		return spec, nil, nil, false, false
	}
	best = l.sessions[0]
	keep := l.standbyLocked()
	for _, s := range l.sessions[1:] {
		if s != keep && s.path.rank() > best.path.rank() && s.peer.Streams() == 0 {
			idle = append(idle, s)
		}
	}
	retry := p2pRetry << min(l.p2pFails, 3)
	if m.linkQUIC(best.peer) {
		retry = pathRetry
	}
	if best.path == PathRelay && !l.hasPath(PathP2P) && m.p2p != nil && time.Since(l.lastP2P) > retry {
		l.lastP2P = time.Now()
		tryP2P = true
	}
	standby = best.path == PathP2P && best.pl == nil && keep == nil && len(l.spec.Relays) > 0
	return l.spec, best, idle, tryP2P, standby
}

// p2pTried records how a try to get off the relay went, and reports
// whether a failure is worth logging: the first, or one that fails another
// way than the last. Each failure in a row doubles the wait before the
// next try of the older hole punching, up to 8 times p2pRetry.
func (m *Mesh) p2pTried(name string, err error) (log bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.links[name]
	if l == nil {
		return err != nil
	}
	if err == nil {
		l.p2pFails, l.p2pErr = 0, ""
		return false
	}
	log = err.Error() != l.p2pErr
	l.p2pFails++
	l.p2pErr = err.Error()
	return log
}

// clientConfig is how this node opens a session to spec's node.
//
// A hub's certificate is pinned on its link, so this node needn't prove a
// token the hub rotated or a node token it spent. The hub admits it by its
// own pinned certificate then.
func (m *Mesh) clientConfig(spec LinkSpec) tunnel.ClientConfig {
	return tunnel.ClientConfig{Identity: m.cfg.Identity, Fingerprint: spec.Fingerprint, Token: spec.Token, Node: m.cfg.Name, Cred: spec.Cred,
		ProofOptional: spec.Kind == KindHub && spec.Fingerprint != "", Version: m.cfg.Version}
}

// connect opens a session to a node: directly if it listens somewhere this
// node can reach, else through a relay. On failure it returns how each way
// failed.
func (m *Mesh) connect(ctx context.Context, spec LinkSpec) ([]Attempt, error) {
	if spec.Name == "" {
		return nil, errors.New("link has no spec")
	}
	cc := m.clientConfig(spec)
	var errs []error
	var as []Attempt
	for _, addr := range spec.Addrs {
		dctx, cancel := context.WithTimeout(ctx, dialTimeout)
		p, err := tunnel.DialTCP(dctx, addr, cc)
		cancel()
		if err == nil {
			err = m.adopt(ctx, p, spec, PathDirect, "", nil)
		}
		if err == nil {
			return nil, nil
		}
		errs = append(errs, err)
		as = append(as, Attempt{Addr: addr, Err: err.Error()})
	}
	if len(spec.Relays) > 0 {
		ras, err := m.connectRelayed(ctx, spec, cc)
		if err == nil {
			return nil, nil
		}
		errs = append(errs, err)
		as = append(as, ras...)
	}
	if len(errs) == 0 {
		err := errors.New("no address or relay to try")
		return []Attempt{{Err: err.Error()}}, err
	}
	return as, errors.Join(errs...)
}

// connectRelayed opens a session to a node through the first of its
// relays that gets one. On failure it returns how each relay failed.
func (m *Mesh) connectRelayed(ctx context.Context, spec LinkSpec, cc tunnel.ClientConfig) ([]Attempt, error) {
	var errs []error
	var as []Attempt
	for _, r := range spec.Relays {
		p, err := m.viaRelay(ctx, r, spec.Name, cc)
		if err == nil {
			err = m.adopt(ctx, p, spec, PathRelay, r, nil)
		}
		if err == nil {
			return nil, nil
		}
		errs = append(errs, fmt.Errorf("via %s: %w", r, err))
		as = append(as, Attempt{Via: r, Err: err.Error()})
	}
	return as, errors.Join(errs...)
}

// adopt checks a new client session is the node the spec names, then
// attaches it with the spec's kind while link, the context of the
// maintain that dialed it, is live. A session it refuses is closed, and
// onEnd runs either way once the session is done.
func (m *Mesh) adopt(link context.Context, p *tunnel.Peer, spec LinkSpec, path Path, via string, onEnd func()) error {
	err := error(nil)
	if p.Name != spec.Name {
		err = fmt.Errorf("expected node %s, reached %s", spec.Name, p.Name)
	} else if spec.Kind == KindPeer && m.cfg.PeerCheck != nil {
		if perr := m.cfg.PeerCheck(spec.Name, p.Fingerprint); perr != nil {
			err = fmt.Errorf("peer %s refused: %w", spec.Name, perr)
		}
	}
	if err != nil {
		_ = p.Close()
		if onEnd != nil {
			onEnd()
		}
		return err
	}
	p.Auth.Kind = spec.Kind
	if !m.attach(link, p, path, via, onEnd) {
		return errClosed
	}
	return nil
}

// viaRelay asks relay to join a stream to target, and runs a handshake with
// target through it.
func (m *Mesh) viaRelay(ctx context.Context, relay, target string, cc tunnel.ClientConfig) (*tunnel.Peer, error) {
	c, err := m.relayStream(ctx, relay, target)
	if err != nil {
		return nil, err
	}
	hctx, cancel := context.WithTimeout(ctx, relayTimeout)
	defer cancel()
	return tunnel.Client(hctx, c, cc)
}

// relayStream opens a raw stream to target through relay.
func (m *Mesh) relayStream(ctx context.Context, relay, target string) (net.Conn, error) {
	rp, err := m.Peer(relay)
	if err != nil {
		return nil, err
	}
	octx, cancel := context.WithTimeout(ctx, relayTimeout)
	defer cancel()
	return rp.OpenAndWait(octx, wire.Header{Op: wire.OpRelay, Node: target})
}

// ProbeVia returns the fingerprint of a node reached through relay, for
// pairing through a hub.
func (m *Mesh) ProbeVia(ctx context.Context, relay, target string) (string, error) {
	c, err := m.relayStream(ctx, relay, target)
	if err != nil {
		return "", err
	}
	return tunnel.Probe(ctx, c)
}

// ConnectOnce opens one session to a node and attaches it, without keeping
// the link up afterwards. Pairing uses it.
func (m *Mesh) ConnectOnce(ctx context.Context, spec LinkSpec) (*tunnel.Peer, error) {
	spec.Dial = false
	m.AddLink(spec)
	if _, err := m.connect(ctx, spec); err != nil {
		return nil, err
	}
	return m.Peer(spec.Name)
}
