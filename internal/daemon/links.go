package daemon

import (
	"context"
	"fmt"
	"net"
	"slices"
	"sync"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// The daemon keeps a mesh link to every team machine and to the hub, if it
// joined one, and introduces its agents to each other so they can link
// directly (or through the hub, or through this machine).

// nodes is the daemon's controller.Nodes.
type nodes struct{ d *Daemon }

// Local is this machine's runtime.
func (n nodes) Local() controller.Node { return controller.LocalNode{RT: n.d.rt} }

// Get is the node called name, reached over its mesh link.
func (n nodes) Get(name string) controller.Node {
	return controller.NewRemoteNode(name, n.d.mesh.Peer).WithDial(
		func(ctx context.Context, p *tunnel.Peer, project, service string, port int) (net.Conn, error) {
			return n.d.mesh.DialOn(ctx, p, "", project, service, port)
		})
}

// Ensure links to a server and waits for it to connect.
func (n nodes) Ensure(ctx context.Context, name string) error {
	s, ok, err := n.d.server(name)
	if !ok {
		if err != nil {
			return err
		}
		return fmt.Errorf("no node named %s: this machine is %s, and no team machine has that name (`displacer machine add` adds one)", name, n.d.rt.Name)
	}
	n.d.linkServer(s)
	wctx, cancel := context.WithTimeout(ctx, n.d.cfg.Daemon.ConnectTimeout)
	defer cancel()
	if _, err := n.d.mesh.WaitPeer(wctx, name); err != nil {
		where := s.Addr
		if s.Direct() == "" {
			where = "the hub"
		}
		return fmt.Errorf("could not connect to %s (via %s): %w", name, where, err)
	}
	return nil
}

// Known is this machine or a server. If the servers can't be read it
// says yes, so a saved placement is kept rather than dropped.
func (n nodes) Known(name string) bool {
	if name == n.d.rt.Name {
		return true
	}
	_, ok, err := n.d.server(name)
	return ok || err != nil
}

// Info is a node's link and build: this machine's, or a mesh link's.
func (n nodes) Info(name string) controller.NodeStatus {
	st := controller.NodeStatus{Name: name}
	if name == n.d.nodeName {
		st.Local, st.Connected, st.Build = true, true, wire.This().Build
		return st
	}
	for _, l := range n.d.mesh.Links() {
		if l.Name == name {
			st.Connected, st.Connecting, st.Path, st.Via = l.Connected, l.Connecting, string(l.Path), l.Via
			nodeVersion(&st, n.d.nodeName, l)
		}
	}
	return st
}

// linkAll links to the hub, every server and the team's control plane, and
// drops the link to an agent that has left the team. The hub and the team
// change while the daemon runs, so this is repeated.
func (d *Daemon) linkAll() {
	if h, ok, err := d.pairs.Hub(); err != nil {
		d.log.Warn("read hub", "err", err)
	} else if ok {
		d.mesh.AddLink(mesh.LinkSpec{Name: h.Name, Kind: mesh.KindHub, Fingerprint: h.Fingerprint,
			Token: h.Token, Addrs: []string{h.Addr}, Dial: true})
	}
	d.linkTeam()
	all, err := d.servers()
	if err != nil {
		d.log.Warn("read servers", "err", err)
		return
	}
	for _, s := range all {
		d.linkServer(s)
	}
	for _, l := range d.mesh.Links() {
		if _, ok := all[l.Name]; !ok && l.Kind == mesh.KindAgent {
			d.mesh.RemoveLink(l.Name)
			d.note("forgot %s: no longer in the team", l.Name)
		}
	}
}

// hubRelays is the joined hub, as a relay for a link; none when this
// machine hasn't joined one.
func (d *Daemon) hubRelays() []string {
	if h, ok, _ := d.pairs.Hub(); ok {
		return []string{h.Name}
	}
	return nil
}

// linkWatch tracks which agents are connected, to introduce new ones.
type linkWatch struct {
	mu sync.Mutex
	up map[string]bool
}

// onLinkChange is the mesh's OnChange: it runs under the mesh's lock, so
// anything that calls back into the mesh runs in a goroutine. An agent
// that links up gets the team's log, is introduced to the other agents,
// settles what instances owe it, is warmed with images and is asked its
// version. A control plane that links up gets the chance to renew this
// device's certificate.
func (d *Daemon) onLinkChange(l mesh.LinkInfo) {
	d.links.mu.Lock()
	was := d.links.up[l.Name]
	d.links.up[l.Name] = l.Connected
	d.links.mu.Unlock()
	switch {
	case l.Connected && !was:
		d.noteAboutAsync(controller.Event{Kind: controller.KindLink, To: l.Name}, "linked to %s %s (%s)", l.Kind, l.Name, describePath(l))
		if l.Kind == mesh.KindAgent {
			d.goTracked(func() { d.machineUp(l.Name) })
			d.goTracked(func() { d.introduce(l.Name) })
			d.goTracked(func() { d.nodeBack(l.Name) })
			d.goTracked(func() { d.warmAgent(l.Name) })
			d.goTracked(func() { d.probeAgent(l.Name) })
		}
		if l.Kind == device.ControlKind {
			d.dev.CertRefused()
		}
	case l.Connected:
		d.noteAboutAsync(controller.Event{Kind: controller.KindLink, To: l.Name}, "link to %s is now %s", l.Name, describePath(l))
	case was:
		d.noteAboutAsync(controller.Event{Kind: controller.KindLink, To: l.Name, Outcome: controller.OutcomeFailed},
			"lost link to %s %s", l.Kind, l.Name)
	}
}

// describePath is a link's path in words: "p2p", or "relay via hub".
func describePath(l mesh.LinkInfo) string {
	if l.Via != "" {
		return string(l.Path) + " via " + l.Via
	}
	return string(l.Path)
}

// introduce tells a newly connected agent about every other connected agent,
// and them about it. The one whose name sorts first opens the link.
func (d *Daemon) introduce(name string) {
	agents, err := d.servers()
	if err != nil {
		return
	}
	a, ok := agents[name]
	if !ok {
		return
	}
	relays := append(d.hubRelays(), d.nodeName)
	for _, o := range agents {
		if o.Name == name {
			continue
		}
		if _, err := d.mesh.Peer(o.Name); err != nil {
			continue
		}
		for _, pair := range [][2]server{{a, o}, {o, a}} {
			to, about := pair[0], pair[1]
			in := wire.Intro{Name: about.Name, Fingerprint: about.Fingerprint, Addrs: serverAddrs(about),
				Initiator: to.Name < about.Name, Relays: slices.Clone(relays)}
			if err := d.mesh.Introduce(d.ctx, to.Name, in); err != nil {
				d.noteAbout(controller.Event{Kind: controller.KindLink, To: to.Name, Outcome: controller.OutcomeFailed},
					"introduce %s to %s: %v", about.Name, to.Name, err)
			}
		}
	}
}
