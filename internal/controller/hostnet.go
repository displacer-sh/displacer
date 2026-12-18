package controller

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

// A host-networked service (compose.Service.HostNetwork) listens on its
// machine's own ports, so its name in the project is a stand-in on every
// node the instance uses, the one it runs on included (want.standIn):
// there the node reaches it on the machine's loopback, elsewhere through
// the tunnel, as any service. It stays where it's first placed. Advice,
// sync and going offline leave it be, and shift moves it with a pause,
// since two copies can't hold the same ports on one machine (nor two
// nodes' names on one engine), after checking its ports are free there.

// hostPorter is a node that says which of a host-networked service's
// ports its machine already uses.
type hostPorter interface {
	HostPorts(ctx context.Context, p wire.HostPortsParams) (wire.HostPorts, error)
}

// HostPorts says which of the ports something on this machine listens on.
func (l LocalNode) HostPorts(ctx context.Context, p wire.HostPortsParams) (wire.HostPorts, error) {
	return l.RT.HostPorts(ctx, p)
}

// HostPorts says which of the ports something on the agent's machine
// listens on.
func (r *RemoteNode) HostPorts(ctx context.Context, p wire.HostPortsParams) (wire.HostPorts, error) {
	var out wire.HostPorts
	return out, r.callFor(ctx, wire.FeatNetworkMode, wire.MHostPorts, p, &out)
}

// checkHostPorts refuses to put host-networked svc on node n while
// something there already listens on one of its ports. Where it runs now
// needs no check.
func (c *Controller) checkHostPorts(ctx context.Context, svc, n string) error {
	s := c.proj.Services[svc]
	ports := c.portsOf(svc)
	if !s.HostNetwork() || n == c.placementOf(svc) || len(ports) == 0 {
		return nil
	}
	hp, ok := c.nodeFor(n).(hostPorter)
	if !ok {
		return nil
	}
	got, err := hp.HostPorts(ctx, wire.HostPortsParams{Project: c.id, Service: svc, Ports: ports})
	if err != nil {
		return fmt.Errorf("%s: checking its ports on %s: %w", svc, n, err)
	}
	if len(got.Taken) > 0 {
		return fmt.Errorf("%s runs with host networking, and something on %s already listens on %s; stop it there, or move %s elsewhere",
			svc, n, portWords(got.Taken), svc)
	}
	return nil
}

// portWords is "port 80" or "ports 80, 443".
func portWords(ports []int) string {
	ps := make([]string, len(ports))
	for i, p := range ports {
		ps[i] = strconv.Itoa(p)
	}
	if len(ps) == 1 {
		return "port " + ps[0]
	}
	return "ports " + strings.Join(ps, ", ")
}

// HostNetworkNote is the warning init and up give for host-networked svc
// on node n.
func HostNetworkNote(svc, n string) string {
	return fmt.Sprintf("%s runs with host networking (network_mode: host) on %s. It listens on that machine's own interfaces, where displacer's published ports listen only on loopback. It stays there until you shift it.",
		svc, n)
}

// hostMoveNote says what changes when host-networked svc moves to n.
func hostMoveNote(svc, n string) string {
	return fmt.Sprintf("%s runs with host networking, so it now listens on %s's interfaces. LAN discovery and host metrics come from %s, and devices outside the project reach it at %s's address. The project still reaches it by name.",
		svc, n, n, n)
}

// noteHostNetwork warns, once per up, about each host-networked service
// and where it runs.
func (c *Controller) noteHostNetwork() {
	for _, svc := range c.proj.SortedNames() {
		if c.proj.Services[svc].HostNetwork() && c.forked(svc) {
			c.event("warning: %s", HostNetworkNote(svc, c.placementOf(svc)))
		}
	}
}

// hostMove is the pause a host-networked service moves with when it has
// no volumes to copy: it stops on from before it starts on to.
func hostMove(s *compose.Service, from, to string) *volumeMove {
	if !s.HostNetwork() || from == to {
		return nil
	}
	return &volumeMove{svc: s.Name, from: from, to: to, sizes: map[string]int64{}}
}
