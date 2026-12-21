package daemon

import (
	"context"
	"errors"
	"sync"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/wire"
)

// statsWindow is how much history the daemon keeps for the UI's charts.
const statsWindow = 5 * time.Minute

// Stats is every machine's recent samples (see Daemon.Stats).
type Stats struct {
	// Seq changes with each round of samples, so a client can tell
	// whether there is anything new.
	Seq      uint64          `json:"seq"`
	Every    time.Duration   `json:"every"`
	Machines []MachineSeries `json:"machines"`
}

// MachineSeries is one machine's samples, oldest first. Error says why
// the latest round has none (an agent that predates stats, say).
type MachineSeries struct {
	Name    string              `json:"name"`
	Samples []wire.MachineStats `json:"samples"`
	Error   string              `json:"error,omitempty"`
}

// EdgeSeries is one source → target pair of an instance: its totals and
// its rates over time, oldest first.
type EdgeSeries struct {
	Source  string       `json:"source"`
	Target  string       `json:"target"`
	Total   wire.Traffic `json:"total"`
	Samples []EdgeSample `json:"samples"`
}

// EdgeSample is a pair's rates between two rounds.
type EdgeSample struct {
	Time   time.Time `json:"t"`
	Conns  float64   `json:"conns"` // connections opened per second
	Bytes  float64   `json:"bytes"` // bytes per second, both ways
	Active int64     `json:"active"`
}

// statsBook holds the samples. The stats loop writes it; the UI reads it.
type statsBook struct {
	mu       sync.Mutex
	size     int // samples kept per series
	seq      uint64
	machines map[string]*ring[wire.MachineStats]
	errs     map[string]string
	fails    map[string]int          // rounds in a row a machine has failed to report
	traffic  map[string]*instTraffic // by instance ID
}

// statsFailsShown is how many rounds in a row a machine that has
// reported before must fail before its error shows. One slow answer from
// a busy machine's Docker is not Docker gone.
const statsFailsShown = 3

// machineSample is one machine's answer in a round of samples.
type machineSample struct {
	s   wire.MachineStats
	err error
}

// newStatsBook keeps statsWindow of samples taken every every.
func newStatsBook(every time.Duration) *statsBook {
	return &statsBook{size: int(statsWindow / max(every, time.Second)), machines: map[string]*ring[wire.MachineStats]{},
		errs: map[string]string{}, fails: map[string]int{}, traffic: map[string]*instTraffic{}}
}

// statsLoop samples every machine and every instance's traffic until ctx ends.
func (d *Daemon) statsLoop(ctx context.Context) {
	t := time.NewTicker(d.cfg.Daemon.StatsEvery)
	defer t.Stop()
	for {
		d.sampleStats(ctx)
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
	}
}

// sampleStats runs one round: machines and instances at once, each bounded
// by the interval so a slow agent can't hold the next round up. A node
// that can't report its traffic is left out. This machine's memory sets
// every instance's memory pressure.
func (d *Daemon) sampleStats(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, max(d.cfg.Daemon.StatsEvery, time.Second))
	defer cancel()
	names := []string{d.nodeName}
	for _, l := range d.mesh.Links() {
		if l.Kind == mesh.KindAgent && l.Connected {
			names = append(names, l.Name)
		}
	}
	ctls := d.controllers()
	ms := make([]machineSample, len(names))
	ts := make([][]wire.Traffic, len(ctls))
	var wg sync.WaitGroup
	n := nodes{d}
	for i, name := range names {
		wg.Go(func() {
			node := n.Get(name)
			if name == d.nodeName {
				node = n.Local()
			}
			ms[i].s, ms[i].err = node.Stats(ctx)
		})
	}
	for i, c := range ctls {
		wg.Go(func() { ts[i], _ = c.Traffic(ctx) })
	}
	wg.Go(func() { d.sampleHubRelease(ctx) })
	wg.Wait()
	now := time.Now()
	if ms[0].err == nil {
		p := controller.Pressure{MemUsed: ms[0].s.MemUsed, MemTotal: ms[0].s.MemTotal,
			Threshold: float64(d.cfg.Daemon.MemoryPressure) / 100, Mem: d.rt.ContainerMem(), At: now}
		for _, c := range ctls {
			c.SetPressure(p)
		}
	}
	d.stats.record(now, names, ms, ctls, ts)
	d.readdress(names, ms)
}

// record stores a round: each machine's sample or why it has none, and
// each instance's traffic. An instance that is no longer up is dropped.
func (b *statsBook) record(now time.Time, names []string, ms []machineSample, ctls []*controller.Controller, ts [][]wire.Traffic) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	clear(b.errs)
	round := map[string]bool{}
	for i, name := range names {
		round[name] = true
		if err := ms[i].err; err != nil {
			b.fails[name]++
			if _, sampled := b.machines[name]; !sampled || b.fails[name] >= statsFailsShown {
				b.errs[name] = statsError(err)
			}
			continue
		}
		delete(b.fails, name)
		r := b.machines[name]
		if r == nil {
			r = newRing[wire.MachineStats](b.size)
			b.machines[name] = r
		}
		r.push(ms[i].s)
	}
	for name := range b.fails {
		if !round[name] {
			delete(b.fails, name)
		}
	}
	live := map[string]bool{}
	for i, c := range ctls {
		id := c.ID()
		live[id] = true
		it := b.traffic[id]
		if it == nil {
			it = newInstTraffic(b.size)
			b.traffic[id] = it
		}
		it.add(now, ts[i])
	}
	for id := range b.traffic {
		if !live[id] {
			delete(b.traffic, id)
		}
	}
}

// statsError is why a machine has no sample, in words.
func statsError(err error) string {
	var fe *wire.FeatureError
	if errors.As(err, &fe) {
		return fe.Error()
	}
	if errors.Is(err, controller.ErrUnsupported) {
		return "its displacer predates stats; redeploy it"
	}
	return err.Error()
}

// controllers is every instance that is up.
func (d *Daemon) controllers() []*controller.Controller {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []*controller.Controller
	for _, p := range d.projects {
		if p.ctl != nil && p.state == "up" {
			out = append(out, p.ctl)
		}
	}
	return out
}

// Stats is every machine's samples over the last few minutes: this one
// first, then agents by name. A machine never sampled has none.
func (d *Daemon) Stats() Stats {
	b := d.stats
	b.mu.Lock()
	defer b.mu.Unlock()
	out := Stats{Seq: b.seq, Every: d.cfg.Daemon.StatsEvery}
	names := []string{d.nodeName}
	for name := range b.machines {
		if name != d.nodeName {
			names = append(names, name)
		}
	}
	for name := range b.errs {
		if _, ok := b.machines[name]; !ok && name != d.nodeName {
			names = append(names, name)
		}
	}
	sortTail(names)
	for _, name := range names {
		s := MachineSeries{Name: name, Error: b.errs[name], Samples: []wire.MachineStats{}}
		if r := b.machines[name]; r != nil {
			s.Samples = r.items()
		}
		out.Machines = append(out.Machines, s)
	}
	return out
}

// Traffic is an instance's pairs and their recent rates.
func (d *Daemon) Traffic(id string) []EdgeSeries {
	b := d.stats
	b.mu.Lock()
	defer b.mu.Unlock()
	if it := b.traffic[id]; it != nil {
		return it.series()
	}
	return []EdgeSeries{}
}

// rateWindow is how far back EdgeRates averages.
const rateWindow = 10 * time.Second

// Rate is a caller → service pair's recent traffic.
type Rate struct {
	RPS float64 `json:"rps"` // connections opened per second
	BPS float64 `json:"bps"` // bytes per second, both ways
}

// EdgeRates is an instance's traffic per caller and called service, keyed
// [caller, callee], averaged over the last ten seconds. A caller that
// couldn't be told apart is "". Pairs on one machine call each other
// directly, past the proxies, so they never appear.
func (d *Daemon) EdgeRates(id string) map[[2]string]Rate {
	return ratesOver(d.Traffic(id), time.Now(), rateWindow)
}

// ratesOver averages each pair's samples newer than window. A pair with
// none in the window is left out.
func ratesOver(es []EdgeSeries, now time.Time, window time.Duration) map[[2]string]Rate {
	out := map[[2]string]Rate{}
	for _, e := range es {
		var r Rate
		n := 0
		for _, s := range e.Samples {
			if now.Sub(s.Time) > window {
				continue
			}
			r.RPS += s.Conns
			r.BPS += s.Bytes
			n++
		}
		if n == 0 {
			continue
		}
		out[[2]string{e.Source, e.Target}] = Rate{RPS: r.RPS / float64(n), BPS: r.BPS / float64(n)}
	}
	return out
}

// Last keeps only each machine's newest n samples (all of them when n <= 0),
// for a client that wants the current figures rather than the history.
func (s Stats) Last(n int) Stats {
	if n <= 0 {
		return s
	}
	out := s
	out.Machines = make([]MachineSeries, len(s.Machines))
	for i, m := range s.Machines {
		if len(m.Samples) > n {
			m.Samples = m.Samples[len(m.Samples)-n:]
		}
		out.Machines[i] = m
	}
	return out
}
