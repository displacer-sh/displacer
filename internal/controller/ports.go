package controller

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

// A service's ports. On a compose network a service is reached on every
// port its image exposes, whether or not the compose file names it, so a
// stand-in on another node has to listen on those too. The image may not
// be on this machine at all: the node that runs the service pulls or
// builds it, publishes the image's ports with the declared ones, and
// reports them (wire.ContainerState.Ports). The controller learns them
// when it starts the service there, and at up from what already runs,
// before it makes any stand-in. Docker is the state: nothing is saved.

// portsOf is the ports svc is reached on: the compose file's and those
// its running container reported.
func (c *Controller) portsOf(svc string) []int {
	var declared []int
	if s := c.proj.Services[svc]; s != nil {
		declared = s.Ports
	}
	c.mu.RLock()
	learned := c.ports[svc]
	c.mu.RUnlock()
	return mergePorts(declared, learned)
}

// mergePorts is the ports in a or b, sorted, each once.
func mergePorts(a, b []int) []int {
	if len(b) == 0 {
		return a
	}
	out := append(slices.Clone(a), b...)
	slices.Sort(out)
	return slices.Compact(out)
}

// proxySpec is the stand-in for svc that slot want w asks for: to the
// instance's own service, or to the base's for an overlay's unforked one,
// on the ports the instance that runs it reaches it on.
func (c *Controller) proxySpec(svc string, w want) wire.ProxySpec {
	c.mu.RLock()
	hold := c.gates[svc] != nil && c.gates[svc].Holding()
	c.mu.RUnlock()
	owner := c
	if w.proj != c.id && c.base != nil {
		owner = c.base
	}
	spec := wire.ProxySpec{Project: c.id, Service: svc, Ports: owner.portsOf(svc), Target: w.target, Hold: hold}
	if s := c.proj.Services[svc]; s != nil { // from another node, a replica's own name reaches any of them
		spec.Aliases = append(slices.Clone(s.Aliases), s.ReplicaAliases(c.proj.Name)...)
	}
	if w.proj != c.id {
		spec.TargetProject = w.proj
	}
	return spec
}

// proxyKey is what applied holds for a proxy made from spec: where it
// sends connections and the ports it listens on, so a proxy made before
// the service's ports were known is made again.
func proxyKey(w want, spec wire.ProxySpec) string {
	ps := make([]string, len(spec.Ports))
	for i, p := range spec.Ports {
		ps[i] = strconv.Itoa(p)
	}
	return w.key() + "|" + strings.Join(ps, ",")
}

// learnPorts records the ports svc's container on node n reports. A node
// that predates reporting them reports none, and svc is reached on its
// compose ports alone, as it was before.
func (c *Controller) learnPorts(ctx context.Context, n, svc string) {
	have, err := c.nodeFor(n).Status(ctx, c.id)
	if err != nil {
		c.log.Debug("learning ports", "node", n, "service", svc, "err", err)
		return
	}
	c.notePorts(have, func(s string) bool { return s == svc })
}

// notePorts records the ports of the service containers in have that
// mine says are the instance's.
func (c *Controller) notePorts(have []wire.ContainerState, mine func(svc string) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cs := range have {
		if cs.Role != "service" || cs.Shared != "" || cs.Service == "" || !mine(cs.Service) {
			continue
		}
		if len(cs.Ports) == 0 {
			delete(c.ports, cs.Service)
		} else {
			c.ports[cs.Service] = slices.Clone(cs.Ports)
		}
	}
}

// refreshProxies makes again svc's proxies that were made for other
// ports, once svc has started and reported its own. A slot whose proxy
// isn't made yet is left to ensureProxies.
func (c *Controller) refreshProxies(ctx context.Context, p plan, svc string) error {
	for _, sl := range sortedKeys(p.slots) {
		if _, s := splitSlot(sl); s != svc {
			continue
		}
		c.mu.RLock()
		made := c.applied[sl] != ""
		c.mu.RUnlock()
		if made {
			if err := c.ensureProxy(ctx, sl, p.slots[sl], false); err != nil {
				return err
			}
		}
	}
	return nil
}

// surveyAtUp, in the reconcile up runs, asks each node the instance may
// have containers on what it holds, before any proxy is made: the ports
// of what already runs go into the proxies, and adopt sorts the rest.
func (c *Controller) surveyAtUp(ctx context.Context, p plan) error {
	if !c.adopting {
		return nil
	}
	c.survey = map[string][]wire.ContainerState{}
	for _, n := range c.knownNodes() {
		if c.skip(n, nil) {
			continue
		}
		have, err := c.nodeFor(n).Status(ctx, c.id)
		if err != nil {
			if !c.skip(n, err) {
				c.log.Warn("adopt: status", "node", n, "err", err)
			}
			continue
		}
		c.survey[n] = have
		c.notePorts(have, func(svc string) bool { return p.slots[slot(n, svc)].real })
	}
	return nil
}

// imagePortsNote warns that svc, which declares no ports, will be reached
// on none on node n, whose build doesn't report its image's. "" if not.
func (c *Controller) imagePortsNote(svc, n string, v NodeVersion) string {
	s := c.proj.Services[svc]
	if n == c.localName() || v.Has(wire.FeatImagePorts) || s == nil || len(s.Ports) > 0 || s.NetworkOf != "" || s.NetworkMode == compose.NetworkNone || s.IsJob() {
		return ""
	}
	f, _ := wire.LookupFeature(wire.FeatImagePorts)
	return fmt.Sprintf("%s declares no ports, so other machines reach it on none: %s runs %s, and reaching the ports its image exposes needs displacer %s or newer. List them under expose: in the compose file, or update %s",
		svc, n, v.Describe(), f.Since, n)
}
