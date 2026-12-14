package demo

import (
	"fmt"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/wire"
)

// What the Projects page reads beyond the shell's sources: each
// service's CPU and memory in the machines' latest samples, the bases'
// branch, and the world's whole event history.

// Info is the world's, with each base on main when it doesn't say.
func (b *Backend) Info() daemon.Info {
	in := b.World.Info()
	ps := make([]daemon.ProjectInfo, len(in.Projects))
	for i, p := range in.Projects {
		if p.Instance == instance.BaseName && p.Branch == "" {
			p.Branch = "main"
		}
		ps[i] = p
	}
	in.Projects = ps
	return in
}

// RecentEvents is the world's history when it keeps one, as a daemon's
// comes from its event log.
func (b *Backend) RecentEvents(project string) []controller.Event {
	h, ok := b.World.(interface{ EventHistory() []controller.Event })
	if !ok {
		return b.World.RecentEvents(project)
	}
	var out []controller.Event
	for _, e := range h.EventHistory() {
		if project == "" || e.Project == project {
			out = append(out, e)
		}
	}
	return out
}

// Stats is the world's, with the services' shares in each machine's
// latest sample: the world's cores and GB per project and machine, split
// over its containers there. Only the default world has them.
func (b *Backend) Stats() daemon.Stats {
	st := b.World.Stats()
	if _, ok := b.World.(*Daemon); !ok {
		return st
	}
	for i, m := range st.Machines {
		if len(m.Samples) == 0 {
			continue
		}
		samples := append([]wire.MachineStats(nil), m.Samples...)
		samples[len(samples)-1].Workloads = workloadsOn(m.Name)
		st.Machines[i].Samples = samples
	}
	return st
}

// workloadsOn is every project's containers on a machine, each a share.
// The shares are uneven: the first container works hardest.
func workloadsOn(machine string) []wire.WorkloadStats {
	var out []wire.WorkloadStats
	for _, p := range projects {
		for _, pl := range p.places {
			if pl.machine != machine || pl.n == 0 {
				continue
			}
			for i := range pl.n {
				w := float64(pl.n-i) / float64(pl.n*(pl.n+1)/2)
				out = append(out, wire.WorkloadStats{Project: p.name, Service: fmt.Sprintf("%s-%d", services[i%len(services)], i),
					CPU: pl.cores * w, MemUsed: uint64(pl.gb * w * (1 << 30))})
			}
		}
	}
	return out
}
