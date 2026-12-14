package demo

import (
	"context"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

// Info is the world's daemon info.
func (d *Daemon) Info() daemon.Info { return d.info }

// Status is an instance's status, or [daemon.ErrNotFound].
func (d *Daemon) Status(_ context.Context, id string) (controller.Status, error) {
	st, ok := d.statuses[id]
	if !ok {
		return controller.Status{}, daemon.ErrNotFound
	}
	return st, nil
}

// Place changes nothing.
func (d *Daemon) Place(context.Context, string, string, string) (controller.PlaceResult, error) {
	return controller.PlaceResult{}, errDemo
}

// PlaceWith changes nothing.
func (d *Daemon) PlaceWith(context.Context, string, string, string, controller.PlaceOptions) (controller.PlaceResult, error) {
	return controller.PlaceResult{}, errDemo
}

// SetOwnBase changes nothing.
func (d *Daemon) SetOwnBase(context.Context, string, bool) (string, error) { return "", errDemo }

// Fork changes nothing.
func (d *Daemon) Fork(context.Context, string, string, string) (controller.PlaceResult, error) {
	return controller.PlaceResult{}, errDemo
}

// Unfork changes nothing.
func (d *Daemon) Unfork(context.Context, string, string) error { return errDemo }

// Sync changes nothing.
func (d *Daemon) Sync(context.Context, string) (controller.SyncResult, error) {
	return controller.SyncResult{}, errDemo
}

// Home changes nothing.
func (d *Daemon) Home(context.Context, string, bool, bool, controller.HomeOptions) ([]controller.HomeResult, error) {
	return nil, errDemo
}

// Logs says the demo has none.
func (d *Daemon) Logs(_ context.Context, id, svc string, _ int) (string, error) {
	return id + " " + svc + ": the demo has no logs\n", nil
}

// Subscribe returns a channel that never receives, since the demo's world
// doesn't change.
func (d *Daemon) Subscribe(string) (<-chan controller.Event, func()) {
	ch := make(chan controller.Event)
	return ch, func() {}
}

// RecentEvents is the three things displacer is doing now, for project
// or for every project when it's empty.
func (d *Daemon) RecentEvents(project string) []controller.Event {
	all := []controller.Event{
		{Time: d.started.Add(-12 * time.Minute), Project: "atlas", Message: "moving qdrant to hetzner-1"},
		{Time: d.started.Add(-22 * time.Minute), Project: "shop", Message: "rebuilding web"},
		{Time: d.started.Add(-7 * time.Minute), Project: "notes-api", Message: "copying db for feat/search"},
	}
	var out []controller.Event
	for _, e := range all {
		if project == "" || e.Project == project {
			out = append(out, e)
		}
	}
	return out
}

// Stats is one round of samples, each machine's engine at the world's
// figures. A machine that's down reports an error instead.
func (d *Daemon) Stats() daemon.Stats {
	st := daemon.Stats{Seq: 1, Every: 5 * time.Second}
	ct := d.containers()
	for _, m := range machines {
		if d.down(m.name) {
			st.Machines = append(st.Machines, daemon.MachineSeries{Name: m.name, Error: "unreachable"})
			continue
		}
		st.Machines = append(st.Machines, daemon.MachineSeries{Name: m.name, Samples: d.history(m, ct[m.name])})
	}
	return st
}

// containers counts every project's containers on each machine.
func (d *Daemon) containers() map[string]int {
	out := map[string]int{}
	for _, p := range projects {
		for _, pl := range p.places {
			out[pl.machine] += pl.n
		}
	}
	return out
}

// EdgeRates is empty: no traffic flows in the demo.
func (d *Daemon) EdgeRates(string) map[[2]string]daemon.Rate { return map[[2]string]daemon.Rate{} }

// Demo reports that this is the demo, so the app can say so.
func (d *Daemon) Demo() bool { return true }

// WebTeam is team acme as riley sees it.
func (d *Daemon) WebTeam() daemon.WebTeam {
	return daemon.WebTeam{Name: "acme", Person: "riley@acme.dev", People: 11}
}

// Pinned is riley's pinned projects, in order.
func (d *Daemon) Pinned() []string { return pinned }

// HostOf names a machine's or a team server's vendor, for its mark.
func (d *Daemon) HostOf(name string) string {
	for _, m := range machines {
		if m.name == name {
			return m.host
		}
	}
	for _, t := range teamServers {
		if t.name == name {
			return t.host
		}
	}
	return ""
}

// ProjectUsage is a project's cores and GB summed over its machines.
func (d *Daemon) ProjectUsage(name string) (cores, gb float64, ok bool) {
	for _, p := range projects {
		if p.name == name {
			for _, pl := range p.places {
				cores += pl.cores
				gb += pl.gb
			}
			return cores, gb, true
		}
	}
	return 0, 0, false
}

// Calls24h is a project's MCP calls in each of the last 24 hours. They're
// made up but always the same, and busier in working hours. Quiet
// projects have none.
func (d *Daemon) Calls24h(name string) []int {
	seed := 0
	for _, p := range projects {
		if p.name == name {
			seed = p.seed
		}
	}
	if seed == 0 {
		return nil
	}
	h := 0
	for i, c := range name {
		h += int(c) * (i + 3)
	}
	out := make([]int, 24)
	for i := range out {
		h = (h*1103515245 + 12345) & 0x7fffffff
		day := 0.15
		if hr := (i + 15) % 24; hr >= 8 && hr <= 20 {
			day = 1
		}
		out[i] = int(float64(h%1000) / 1000 * float64(seed) * 3 * day)
	}
	return out
}
