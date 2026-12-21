package node

import (
	"cmp"
	"context"
	"os"
	"runtime"
	"slices"
	"sync"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

const (
	engineEvery = 5 * time.Minute // CPUs and memory hardly change
	diskEvery   = time.Minute     // the engine walks its data to answer
	statsReads  = 8               // container stats read at once
)

// sampler works out a node's machine stats. CPU and network are rates, so
// it keeps each running container's last counters; whoever asks, and
// however often, gets the rate since the last time anyone asked.
type sampler struct {
	mu        sync.Mutex
	prev      map[string]engine.Usage
	engine    engine.Info
	engineAt  time.Time
	platform  *wire.Platform
	disk      uint64
	diskTotal uint64
	diskAt    time.Time
	mem       map[string]uint64 // container name -> working set, as last sampled
}

// Stats samples this node's engine (MStats). It reads the engine's info
// and disk usage only now and then, and a failed disk read waits for the
// next turn too. The disk's total size is known only on Linux: elsewhere
// the engine runs in a VM whose disk the node can't see.
func (r *Runtime) Stats(ctx context.Context) (wire.MachineStats, error) {
	s := &r.stats
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.Sub(s.engineAt) > engineEvery {
		e, err := r.Engine.Info(ctx)
		if err != nil {
			return wire.MachineStats{}, err
		}
		s.engine, s.engineAt = e, now
		s.platform = platformOf(r.Engine.Kind(), e.Provider, runtime.GOOS == "linux", os.DirFS("/"))
	}
	if now.Sub(s.diskAt) > diskEvery {
		s.diskAt = now
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if used, err := r.Engine.DiskUsed(dctx); err == nil {
			s.disk = used
		} else {
			r.opts.Log.Debug("docker disk usage", "err", err)
		}
		cancel()
		if runtime.GOOS == "linux" {
			s.diskTotal = fsSize(s.engine.RootDir)
		}
	}
	cur, names, err := r.usages(ctx)
	if err != nil {
		return wire.MachineStats{}, err
	}
	s.mem = make(map[string]uint64, len(cur))
	for id, u := range cur {
		s.mem[names[id]] = u.Mem
	}
	out := rollup(s.prev, cur, s.engine.CPUs)
	out.Workloads = shares(s.prev, cur, r.services(ctx))
	s.prev = cur
	out.Time, out.CPUs, out.MemTotal = now, s.engine.CPUs, s.engine.MemTotal
	out.DiskUsed, out.DiskTotal = s.disk, s.diskTotal
	out.Platform = s.platform
	if r.opts.Reach != nil {
		out.Reach = r.opts.Reach()
	}
	return out, nil
}

// ContainerMem is each running container's memory (working set) by name,
// as of the last Stats.
func (r *Runtime) ContainerMem() map[string]uint64 {
	s := &r.stats
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]uint64, len(s.mem))
	for k, v := range s.mem {
		out[k] = v
	}
	return out
}

// statsFor is Stats as owner sees it (MStats): on an owned runtime only
// the owner's own services, in the owner's names, so no one learns
// another's projects.
func (r *Runtime) statsFor(ctx context.Context, owner string) (wire.MachineStats, error) {
	out, err := r.Stats(ctx)
	out.Workloads = r.ownWorkloads(out.Workloads, owner)
	out.Release = r.releaseStatus()
	return out, err
}

// ownWorkloads is ws as owner may see them: all of them on a runtime that
// isn't owned, else the owner's own with their project unscoped.
func (r *Runtime) ownWorkloads(ws []wire.WorkloadStats, owner string) []wire.WorkloadStats {
	if !r.opts.Owned {
		return ws
	}
	var own []wire.WorkloadStats
	for _, w := range ws {
		if o, p := r.unscope(w.Project); o == owner && o != "" {
			w.Project = p
			own = append(own, w)
		}
	}
	return own
}

// services is the running services' labels by workload ID and by name.
// A failure leaves them out: the machine's own figures still stand.
func (r *Runtime) services(ctx context.Context) map[string]map[string]string {
	ws, err := r.Engine.List(ctx, LabelRole+"=service", LabelNode+"="+r.Name)
	if err != nil {
		r.opts.Log.Debug("list services for stats", "err", err)
		return nil
	}
	out := make(map[string]map[string]string, 2*len(ws))
	for _, w := range ws {
		out[w.ID] = w.Labels
		if w.Name != "" {
			out[w.Name] = w.Labels
		}
	}
	return out
}

// shares is each running service's CPU and memory, sorted by project and
// service. Containers that aren't displacer's services are left out.
func shares(prev, cur map[string]engine.Usage, labels map[string]map[string]string) []wire.WorkloadStats {
	var out []wire.WorkloadStats
	for id, u := range cur {
		l := labels[id]
		if l == nil || l[LabelProject] == "" {
			continue
		}
		w := wire.WorkloadStats{Project: l[LabelProject], Service: l[LabelService], MemUsed: u.Mem}
		if p, ok := prev[id]; ok && u.CPU >= p.CPU {
			if dt := u.Read.Sub(p.Read); dt > 0 {
				w.CPU = float64(u.CPU-p.CPU) / float64(dt.Nanoseconds())
			}
		}
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b wire.WorkloadStats) int {
		return cmp.Or(cmp.Compare(a.Project, b.Project), cmp.Compare(a.Service, b.Service))
	})
	return mergeReplicas(out)
}

// mergeReplicas adds up the rows of a service's replicas into one, in
// shares sorted by project and service.
func mergeReplicas(ws []wire.WorkloadStats) []wire.WorkloadStats {
	out := ws[:0]
	for _, w := range ws {
		if n := len(out); n > 0 && out[n-1].Project == w.Project && out[n-1].Service == w.Service {
			out[n-1].CPU += w.CPU
			out[n-1].MemUsed += w.MemUsed
			continue
		}
		out = append(out, w)
	}
	return out
}

// usages reads every running container's counters, and their names. One
// that stops between the listing and its read is left out.
func (r *Runtime) usages(ctx context.Context) (map[string]engine.Usage, map[string]string, error) {
	ids, err := r.Engine.Running(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[string]engine.Usage, len(ids))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, statsReads)
	for id := range ids {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			u, err := r.Engine.Usage(cctx, id)
			if err != nil {
				return
			}
			mu.Lock()
			out[id] = u
			mu.Unlock()
		})
	}
	wg.Wait()
	return out, ids, nil
}

// rollup adds up the containers: memory as it is now, CPU and network as
// rates since each one's previous reading. A container seen for the first
// time, or whose counters went backwards (it restarted), counts towards
// memory only until its next reading. CPU is summed as CPU nanoseconds
// used per wall nanosecond over all containers, then taken as a share of
// the machine's CPUs.
func rollup(prev, cur map[string]engine.Usage, cpus int) wire.MachineStats {
	var out wire.MachineStats
	var cpuNs float64
	for id, u := range cur {
		out.Containers++
		out.MemUsed += u.Mem
		p, ok := prev[id]
		if !ok || u.CPU < p.CPU || u.RxB < p.RxB || u.TxB < p.TxB {
			continue
		}
		dt := u.Read.Sub(p.Read)
		if dt <= 0 {
			continue
		}
		cpuNs += float64(u.CPU-p.CPU) / float64(dt.Nanoseconds())
		out.NetRx += float64(u.RxB-p.RxB) / dt.Seconds()
		out.NetTx += float64(u.TxB-p.TxB) / dt.Seconds()
	}
	if cpus > 0 {
		out.CPUPercent = min(100, cpuNs/float64(cpus)*100)
	}
	return out
}
