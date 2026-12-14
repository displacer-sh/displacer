package mesh

import (
	"context"
	"net"

	"displacer.sh/displacer/internal/tunnel"
)

// HubSpec is how a node reaches the hub it joined.
type HubSpec struct {
	Name        string `json:"name"`
	Addr        string `json:"addr"`
	Token       string `json:"token"`
	Fingerprint string `json:"fingerprint"`
}

// JoinHub connects to a hub and keeps the link up. A hub with no pinned
// fingerprint or unknown name is trusted on first use: the returned spec has
// both filled in, for the caller to save.
func (m *Mesh) JoinHub(ctx context.Context, hub HubSpec) (HubSpec, error) {
	if hub.Fingerprint == "" || hub.Name == "" {
		dctx, cancel := context.WithTimeout(ctx, dialTimeout)
		defer cancel()
		fp := hub.Fingerprint
		if fp == "" {
			conn, err := (&net.Dialer{}).DialContext(dctx, "tcp", hub.Addr)
			if err != nil {
				return hub, err
			}
			if fp, err = tunnel.Probe(dctx, conn); err != nil {
				return hub, err
			}
		}
		p, err := tunnel.DialTCP(dctx, hub.Addr, tunnel.ClientConfig{
			Identity: m.cfg.Identity, Fingerprint: fp, Token: hub.Token, Node: m.cfg.Name, Version: m.cfg.Version})
		if err != nil {
			return hub, err
		}
		_ = p.Close()
		hub.Fingerprint, hub.Name = fp, p.Name
	}
	m.AddLink(LinkSpec{Name: hub.Name, Kind: KindHub, Fingerprint: hub.Fingerprint, Token: hub.Token,
		Addrs: []string{hub.Addr}, Dial: true})
	return hub, nil
}

// Hub returns the name of the hub this node has joined, if any.
func (m *Mesh) Hub() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, l := range m.links {
		if l.spec.Kind == KindHub {
			return name
		}
	}
	return ""
}
