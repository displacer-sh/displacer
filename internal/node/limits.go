package node

import (
	"context"
	"fmt"
	"strconv"

	units "github.com/docker/go-units"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// Limits cap what one owner's service containers may take on an owned
// runtime (an agent shared by several people). Memory and CPUs count the
// Docker limits of the owner's awake containers (asleep ones free theirs);
// Containers counts every service container, asleep included. Proxies are
// not counted. 0 is no cap.
type Limits struct {
	Memory     int64 // bytes
	NanoCPUs   int64 // billionths of a CPU
	Containers int
	// ServiceMemory and ServiceNanoCPUs are the limits a container gets
	// when its service names none, while Memory or NanoCPUs caps its owner:
	// a container without a limit could take all of them.
	ServiceMemory   int64
	ServiceNanoCPUs int64
}

// Labels a service container carries for limits and sleep: what Docker
// can't say from a container list.
const (
	LabelMemory  = "io.displacer.memory"   // its memory limit, bytes
	LabelCPUs    = "io.displacer.nanocpus" // its CPU limit, 1e-9 CPUs
	LabelPorts   = "io.displacer.ports"    // its container ports, comma-separated
	LabelDepends = "io.displacer.depends"  // its depends_on, comma-separated
	LabelSleep   = "io.displacer.sleep"    // "never" to stay up when idle
	// LabelConditions is its depends_on conditions, "db=healthy,cache=started"
	// (wire.ServiceSpec.Conditions). A container without it, made for an
	// older laptop, waits for every dependency it wakes to be ready.
	LabelConditions = "io.displacer.conditions"
)

// fill gives s the per-service defaults its owner's caps call for, when
// capped.
func (l Limits) fill(s *wire.ServiceSpec, capped bool) {
	if !capped {
		return
	}
	if l.Memory > 0 && s.Memory == 0 {
		s.Memory = l.ServiceMemory
	}
	if l.NanoCPUs > 0 && s.NanoCPUs == 0 {
		s.NanoCPUs = l.ServiceNanoCPUs
	}
}

// usage is what an owner's service containers on a node take.
type usage struct {
	memory, nanoCPUs int64 // of awake ones
	awake            int
	containers       int // asleep included
}

// check refuses to add a service's containers to u that would take an
// owner past l: ones that need memory and nanoCPUs in all while awake,
// and added more toward Containers (0 for ones it already has, waking).
func (l Limits) check(node, service string, u usage, memory, nanoCPUs int64, added int) error {
	if added > 0 && l.Containers > 0 && u.containers+added > l.Containers {
		return fmt.Errorf("can't run %s on %s: your limit of %d service containers there (DISPLACER_OWNER_CONTAINERS) is reached, asleep ones included; take a service down or place it elsewhere",
			service, node, l.Containers)
	}
	if l.Memory > 0 && u.memory+memory > l.Memory {
		return fmt.Errorf("can't run %s on %s: it needs %s of memory, and your limit there (DISPLACER_OWNER_MEMORY) is %s, of which %d awake services use %s",
			service, node, size(memory), size(l.Memory), u.awake, size(u.memory))
	}
	if l.NanoCPUs > 0 && u.nanoCPUs+nanoCPUs > l.NanoCPUs {
		return fmt.Errorf("can't run %s on %s: it needs %s CPUs, and your limit there (DISPLACER_OWNER_CPUS) is %s, of which %d awake services use %s",
			service, node, cpus(nanoCPUs), cpus(l.NanoCPUs), u.awake, cpus(u.nanoCPUs))
	}
	return nil
}

// size writes bytes for an error message.
func size(b int64) string { return units.BytesSize(float64(b)) }

// cpus writes billionths of a CPU as CPUs.
func cpus(n int64) string { return strconv.FormatFloat(float64(n)/1e9, 'f', -1, 64) }

// owner is whose project p is here; "" on a runtime that isn't owned.
func (r *Runtime) owner(p string) string {
	o, _ := r.unscope(p)
	return o
}

// capped reports whether owner o's containers here are limited at all.
func (r *Runtime) capped(o string) bool {
	l := r.opts.Limits
	return r.opts.Owned && o != "" && (l.Memory > 0 || l.NanoCPUs > 0 || l.Containers > 0)
}

// ownerUsage adds up owner o's service containers on this node, but
// project's service's (being replaced or woken), all its replicas.
func (r *Runtime) ownerUsage(ctx context.Context, o, project, service string) (usage, error) {
	cs, err := r.Engine.List(ctx, LabelOwner+"="+o, LabelNode+"="+r.Name, LabelRole+"=service")
	if err != nil {
		return usage{}, err
	}
	var u usage
	for _, c := range cs {
		if c.Labels[LabelProject] == project && c.Labels[LabelService] == service {
			continue
		}
		u.containers++
		if c.State == engine.StateRunning || c.State == engine.StateRestarting {
			u.awake++
			u.memory += labelInt(c.Labels, LabelMemory)
			u.nanoCPUs += labelInt(c.Labels, LabelCPUs)
		}
	}
	return u, nil
}

// fits checks that owner o can have project's service awake here with the
// given limits, its replicas' together; added is how many containers it
// makes that o doesn't have yet, 0 for a wake. Callers hold limitMu, so
// two starts can't both take the last room.
func (r *Runtime) fits(ctx context.Context, project, service string, memory, nanoCPUs int64, added int) error {
	o := r.owner(project)
	if !r.capped(o) {
		return nil
	}
	u, err := r.ownerUsage(ctx, o, project, service)
	if err != nil {
		return err
	}
	return r.opts.Limits.check(r.Name, service, u, memory, nanoCPUs, added)
}

// labelInt reads a number label, 0 if it's missing or bad.
func labelInt(l map[string]string, key string) int64 {
	n, _ := strconv.ParseInt(l[key], 10, 64)
	return n
}
