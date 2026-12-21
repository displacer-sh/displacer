package mesh

import (
	"context"
	"errors"
	"fmt"
	"net"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Listen accepts sessions on ln until ctx ends.
func (m *Mesh) Listen(ctx context.Context, ln net.Listener) error {
	return tunnel.Listen(ctx, ln, m.serverConfig(), func(p *tunnel.Peer) {
		name, kind := p.ReachedAs, p.Auth.Kind
		if m.attach(m.ctx, p, PathDirect, "", nil) && name != "" && m.cfg.ReachedAs != nil &&
			(kind == KindController || kind == KindPeer) {
			m.cfg.ReachedAs(name)
		}
	})
}

// serverConfig is how this node accepts sessions. A hub with node tokens
// and pins also accepts a node that proves its name's one-time token.
func (m *Mesh) serverConfig() tunnel.ServerConfig {
	cfg := tunnel.ServerConfig{Identity: m.cfg.Identity, Name: m.cfg.Name, Token: m.cfg.Token, Authorize: m.authorize,
		Version: m.cfg.Version}
	if m.cfg.Role == RoleHub && m.cfg.NodeTokens != nil && m.cfg.Pins != nil {
		cfg.NodeTokens, cfg.AuthorizeNode = m.cfg.NodeTokens.Tokens, m.authorizeNode
	}
	return cfg
}

// authorizeNode registers a node that proved a one-time token, its name's
// or an open one (hubs). It pins the name to the node's certificate and
// spends the token, so from then on only that certificate gets the name.
func (m *Mesh) authorizeNode(h wire.Hello, fp, token string) (tunnel.Auth, error) {
	auth := tunnel.Auth{STUN: m.cfg.STUNPort}
	if err := m.nameFree(h.Node, fp); err != nil {
		return auth, err
	}
	if pinned, err := m.cfg.Pins.Fingerprint(h.Node); err != nil {
		return auth, err
	} else if pinned != "" && pinned != fp {
		return auth, fmt.Errorf("node name %q is registered with another certificate; choose another name", h.Node)
	}
	if err := m.cfg.NodeTokens.Spend(h.Node, token); err != nil {
		return auth, err
	}
	if err := m.cfg.Pins.Pin(h.Node, fp); err != nil {
		return auth, err
	}
	m.cfg.Log.Info("node registered with its one-time token", "node", h.Node, "fingerprint", fp)
	auth.Kind = KindMember
	return auth, nil
}

// authorize decides about a node whose handshake didn't use a node token.
// It accepts, in order:
//
//   - a node with a team credential and no token, as Config.TeamAuth says;
//   - a node that proved this node's token (see authorizeToken);
//   - a node whose certificate is pinned on a link this node opens, or on
//     a hub a member whose name is pinned to its certificate (see
//     authorizeKnown);
//   - on a control plane, any other node, as a KindClient.
//
// A name can't be taken by a second certificate while the first one's
// link stands (see nameFreeLocked).
func (m *Mesh) authorize(h wire.Hello, fp string, tokenOK bool) (tunnel.Auth, error) {
	switch {
	case !tokenOK && len(h.Cred) > 0 && m.cfg.TeamAuth != nil:
		return m.authorizeCred(h, fp)
	case tokenOK:
		return m.authorizeToken(h, fp)
	}
	return m.authorizeKnown(h, fp)
}

// authorizeCred asks Config.TeamAuth about a node's team credential.
func (m *Mesh) authorizeCred(h wire.Hello, fp string) (tunnel.Auth, error) {
	auth := tunnel.Auth{STUN: m.cfg.STUNPort}
	if err := m.nameFree(h.Node, fp); err != nil {
		return auth, err
	}
	a, err := m.cfg.TeamAuth(h.Cred, h.Node, fp)
	if err != nil {
		return auth, err
	}
	a.STUN = auth.STUN
	return a, nil
}

// authorizeToken admits a node that proved this node's token. With
// Config.TokenAuth set, that decides. Otherwise a hub makes it a member
// and pins its name to its certificate, and any other node makes it a
// controller whose owner is its certificate.
func (m *Mesh) authorizeToken(h wire.Hello, fp string) (tunnel.Auth, error) {
	auth := tunnel.Auth{STUN: m.cfg.STUNPort}
	if err := m.nameFree(h.Node, fp); err != nil {
		return auth, err
	}
	if m.cfg.TokenAuth != nil {
		a, err := m.cfg.TokenAuth(h.Node, fp)
		if err != nil {
			return auth, err
		}
		a.STUN = auth.STUN
		return a, nil
	}
	if m.cfg.Role == RoleHub {
		if m.cfg.Pins != nil {
			if err := m.cfg.Pins.Pin(h.Node, fp); err != nil {
				return auth, err
			}
		}
		auth.Kind = KindMember
		return auth, nil
	}
	auth.Kind = KindController
	auth.Owner = tunnel.OwnerID(fp)
	return auth, nil
}

// authorizeKnown admits a node that proved no token by its certificate:
// one pinned on a link this node opens (checked by Config.PeerCheck for
// an introduced peer), a hub member whose name is pinned to it, or any
// node at all on a control plane.
func (m *Mesh) authorizeKnown(h wire.Hello, fp string) (tunnel.Auth, error) {
	auth := tunnel.Auth{STUN: m.cfg.STUNPort}
	m.mu.Lock()
	l := m.links[h.Node]
	m.mu.Unlock()
	if l != nil && l.spec.Fingerprint != "" && l.spec.Fingerprint == fp && !dialedIn(l.spec.Kind) {
		if l.spec.Kind == KindPeer && m.cfg.PeerCheck != nil {
			if err := m.cfg.PeerCheck(h.Node, fp); err != nil {
				return auth, err
			}
		}
		auth.Kind = l.spec.Kind
		return auth, nil
	}
	if m.pinnedMember(h.Node, fp) {
		if err := m.nameFree(h.Node, fp); err != nil {
			return auth, err
		}
		auth.Kind = KindMember
		return auth, nil
	}
	if m.cfg.Role == RoleControl {
		if err := m.nameFree(h.Node, fp); err != nil {
			return auth, err
		}
		auth.Kind = KindClient
		return auth, nil
	}
	return auth, errors.New("unauthorized: bad token, or a node this one hasn't been introduced to")
}

// pinnedMember reports whether a hub has name pinned to fp. A node that
// registered before, with the shared token or its own, comes back by its
// certificate. `hub forget` releases a name and so shuts its node out.
func (m *Mesh) pinnedMember(name, fp string) bool {
	if m.cfg.Role != RoleHub || m.cfg.Pins == nil {
		return false
	}
	pinned, err := m.cfg.Pins.Fingerprint(name)
	return err == nil && pinned != "" && pinned == fp
}

// nameFree is nameFreeLocked, taking m.mu.
func (m *Mesh) nameFree(name, fp string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.nameFreeLocked(name, fp)
}

// nameFreeLocked refuses a certificate under a name another certificate
// holds here: a link this node keeps (a hub, an introduced peer, a team
// machine), or a node that connected in and is still connected. Otherwise
// one token holder calling itself "pg" or "alice" would be handed the
// streams meant for that node. A node that connected in and has gone may
// come back with a new certificate (a re-created identity). m.mu is held.
func (m *Mesh) nameFreeLocked(name, fp string) error {
	l := m.links[name]
	if l == nil || l.spec.Fingerprint == "" || l.spec.Fingerprint == fp {
		return nil
	}
	if dialedIn(l.spec.Kind) && len(l.sessions) == 0 {
		return nil
	}
	return fmt.Errorf("node name %q is in use here by another certificate; give this node another name", name)
}
