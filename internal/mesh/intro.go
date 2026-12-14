package mesh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Introduce tells node to about another node, so the two can link to each
// other directly. Laptops introduce their agents.
func (m *Mesh) Introduce(ctx context.Context, to string, in wire.Intro) error {
	p, err := m.Peer(to)
	if err != nil {
		return err
	}
	return p.Call(ctx, wire.MIntroduce, in, nil)
}

// introduced takes a controller's introduction to another agent and adds
// it as a KindPeer link. Several owners may introduce the same agent, and
// the peer may then dial the projects of each of them. None may point a
// name another owner introduced at a different certificate.
func (m *Mesh) introduced(p *tunnel.Peer, params json.RawMessage) error {
	if p.Auth.Kind != KindController || p.Auth.Owner == "" {
		return errors.New("only a controller introduces nodes")
	}
	var in wire.Intro
	if err := json.Unmarshal(params, &in); err != nil {
		return err
	}
	if !tunnel.ValidName(in.Name) || in.Name == m.cfg.Name || in.Fingerprint == "" {
		return errors.New("bad introduction")
	}
	if m.cfg.PeerCheck != nil {
		if err := m.cfg.PeerCheck(in.Name, in.Fingerprint); err != nil {
			return fmt.Errorf("introduction of %s refused: %w", in.Name, err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.links[in.Name]
	if l != nil && l.spec.Kind != KindPeer {
		return fmt.Errorf("%s is already linked as a %s", in.Name, l.spec.Kind)
	}
	changed := l == nil || l.spec.Fingerprint != in.Fingerprint
	if changed && l != nil {
		for o := range l.owners {
			if o != p.Auth.Owner {
				return fmt.Errorf("%s was introduced here with another certificate by another owner; give one of them another name", in.Name)
			}
		}
	}
	m.addLinkLocked(LinkSpec{Name: in.Name, Kind: KindPeer, Fingerprint: in.Fingerprint,
		Addrs: in.Addrs, Relays: in.Relays, Dial: in.Initiator, Cred: m.cfg.PeerCred})
	l = m.links[in.Name]
	if changed || l.owners == nil {
		l.owners = map[string]bool{}
	}
	l.owners[p.Auth.Owner] = true
	return nil
}

// introducedBy reports whether owner introduced the peer name here.
func (m *Mesh) introducedBy(name, owner string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.links[name]
	return owner != "" && l != nil && l.owners[owner]
}
