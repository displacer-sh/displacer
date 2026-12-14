package demo

import (
	"context"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
)

// Backend is a demo world as the daemon's socket handlers take it
// (daemon.Backend), so `displacer ui-demo` serves the app's UI the very
// routes the daemon does, over the world's made-up state. It changes
// nothing: every action answers that the demo changes nothing.
type Backend struct {
	World
	snap  *daemon.Snapshot
	mem   memory
	looks looks
}

var _ daemon.Backend = (*Backend)(nil)

// NewBackend wraps a world from Open. Run keeps its snapshot.
func NewBackend(w World) *Backend {
	return &Backend{World: w, snap: daemon.NewSnapshot(w, 0)}
}

// Run keeps the snapshot until ctx ends.
func (b *Backend) Run(ctx context.Context) { b.snap.Run(ctx) }

// Snapshot is the world's snapshot.
func (b *Backend) Snapshot() *daemon.Snapshot { return b.snap }

// Prefs are the world's pins.
func (b *Backend) Prefs() (daemon.Prefs, error) {
	p := daemon.Prefs{Pinned: []string{}}
	if s, ok := b.World.(pinSource); ok {
		p.Pinned = append(p.Pinned, s.Pinned()...)
	}
	b.lookPrefs(&p)
	return p, nil
}

// ChangePrefs changes nothing but when the person looked.
func (b *Backend) ChangePrefs(c daemon.PrefsChange) (daemon.Prefs, error) {
	if b.look(c) {
		return b.Prefs()
	}
	return daemon.Prefs{}, errDemo
}

// TeamSummary is the world's team, as the sidebar's switcher shows it.
func (b *Backend) TeamSummary() (device.Summary, error) {
	s := device.Summary{Machines: []string{}}
	if t, ok := b.World.(teamSource); ok {
		w := t.WebTeam()
		s.Name, s.Person, s.Identity, s.People = w.Name, w.Person, w.Person, w.People
	}
	return s, nil
}

// WebMachines is the world's machines, when it has them.
func (b *Backend) WebMachines() ([]daemon.MachineView, error) {
	if m, ok := b.World.(interface {
		WebMachines() ([]daemon.MachineView, error)
	}); ok {
		return m.WebMachines()
	}
	return []daemon.MachineView{}, nil
}

// HostOf is the world's host for a machine, when it says.
func (b *Backend) HostOf(machine string) string {
	if h, ok := b.World.(hostSource); ok {
		return h.HostOf(machine)
	}
	return ""
}

// MapExtra is the world's made-up latency, links and team machines.
func (b *Backend) MapExtra(project string) daemon.MapExtra {
	if m, ok := b.World.(interface{ MapExtra(string) daemon.MapExtra }); ok {
		return m.MapExtra(project)
	}
	return daemon.MapExtra{}
}

// SetBase changes nothing.
func (b *Backend) SetBase(context.Context, string, bool, bool) (string, error) {
	return "", errDemo
}
