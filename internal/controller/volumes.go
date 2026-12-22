package controller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

// A service's named volumes go with it when it changes node, unless its
// x-displacer.volumes is fresh. Each volume keeps one name on every node,
// so the copy on the target is the one the service mounts there. This
// file decides what moves and copies it. move.go is the order of a move.

// volumeName is the Docker volume a service mount i uses on every node, or
// "" for a bind mount.
func (c *Controller) volumeName(svc string, i int, v compose.Volume) string {
	return volumeNameFor(c.id, svc, i, v)
}

// volumeNameFor is volumeName for the instance with runtime name id.
func volumeNameFor(id, svc string, i int, v compose.Volume) string {
	switch {
	case v.Bind:
		return ""
	case v.Source == "":
		return fmt.Sprintf("dx_%s_%s_anon%d", id, svc, i)
	default:
		return "dx_" + id + "_" + v.Source
	}
}

// volumeRequest is the x-displacer.size of svc's volume name, in bytes;
// 0 if it names none.
func (c *Controller) volumeRequest(svc, name string) int64 {
	for i, v := range c.proj.Services[svc].Volumes {
		if c.volumeName(svc, i, v) == name {
			return v.Size
		}
	}
	return 0
}

// movableVolumes is the volumes svc takes with it, and notes about the
// ones it doesn't: bind mounts never move, a tmpfs volume has nothing to
// move, and a named volume another service also mounts can't be read
// consistently while that one runs.
func (c *Controller) movableVolumes(svc string) (names, notes []string) {
	s := c.proj.Services[svc]
	for i, v := range s.Volumes {
		name := c.volumeName(svc, i, v)
		if name == "" || v.Made.Tmpfs() {
			continue // a tmpfs holds nothing: the target makes its own
		}
		if other := c.alsoMounts(svc, v.Source); other != "" {
			notes = append(notes, fmt.Sprintf("volume %s is shared with %s, so it isn't moved; %s uses the target node's copy", v.Source, other, svc))
			continue
		}
		names = append(names, name)
	}
	return names, notes
}

// alsoMounts is another service mounting named volume src, if any: not
// svc itself, nor a job that moves with it.
func (c *Controller) alsoMounts(svc, src string) string {
	if src == "" {
		return ""
	}
	for _, name := range c.proj.SortedNames() {
		if name == svc || c.proj.Leader(name) == c.proj.Leader(svc) {
			continue
		}
		for _, v := range c.proj.Services[name].Volumes {
			if !v.Bind && v.Source == src {
				return name
			}
		}
	}
	return ""
}

// volumeMove is the data a move carries.
type volumeMove struct {
	svc, from, to string
	volumes       []string         // to copy, in mount order
	sizes         map[string]int64 // on the source; -1 unknown
}

// total is the source's size of the volumes, or -1 if any is unknown.
func (m *volumeMove) total() int64 {
	var t int64
	for _, v := range m.volumes {
		s := m.sizes[v]
		if s < 0 {
			return -1
		}
		t += s
	}
	return t
}

// planVolumes works out what moving svc from one node to another copies,
// asking both nodes and stopping nothing. It returns nil when there is
// nothing to copy, and an error when the move must not go ahead: an agent
// that can't move volumes, or a target that already holds data of its own.
func (c *Controller) planVolumes(ctx context.Context, svc, from, to string, fresh bool) (*volumeMove, []string, error) {
	s := c.proj.Services[svc]
	if fresh || s.VolumeMode == compose.VolumesFresh {
		if len(s.Volumes) > 0 {
			return nil, []string{fmt.Sprintf("%s's volumes weren't copied (fresh); it uses %s's own", svc, to)}, nil
		}
		return nil, nil, nil
	}
	names, notes := c.movableVolumes(svc)
	if len(names) == 0 {
		return nil, notes, nil
	}
	ask := wire.VolumesParams{Project: c.id, Volumes: names}
	src, err := c.nodeFor(from).Volumes(ctx, ask)
	if err != nil {
		return nil, notes, volumesErr(svc, from, err)
	}
	dst, err := c.nodeFor(to).Volumes(ctx, ask)
	if err != nil {
		return nil, notes, volumesErr(svc, to, err)
	}
	if src.Engine != "" && src.Engine == dst.Engine {
		return nil, append(notes, fmt.Sprintf("%s and %s share one Docker engine, so %s's volumes are already there", from, to, svc)), nil
	}
	src, notes = c.skipCaches(svc, from, to, src, dst, notes)
	m, notes, err := decideVolumes(svc, from, to, src, dst, notes)
	if err != nil || m == nil {
		return m, notes, err
	}
	caps, err := c.nodeFor(to).Caps(ctx)
	if err == nil && caps.SizedVolumes {
		if err := c.checkFits(m); err != nil {
			return nil, notes, err
		}
	}
	return m, notes, nil
}

// checkFits refuses a move that brings a volume more data than its
// x-displacer.size, for a target whose volumes keep the size they're
// made with. It's checked before anything stops; the target refuses too,
// but only once the copy has begun.
func (c *Controller) checkFits(m *volumeMove) error {
	for _, v := range m.volumes {
		named, data := c.volumeRequest(m.svc, v), m.sizes[v]
		if named > 0 && data > named {
			return fmt.Errorf("%s: volume %s holds %s, more than its x-displacer.size of %s on %s; raise the size, or `shift --fresh` to start with an empty one",
				m.svc, v, BinaryBytes(data), BinaryBytes(named), m.to)
		}
	}
	return nil
}

// decideVolumes compares the two nodes' volumes: a volume the source never
// created has nothing to copy, and a target volume with data in it stops
// the move.
func decideVolumes(svc, from, to string, src, dst wire.VolumesInfo, notes []string) (*volumeMove, []string, error) {
	there := map[string]wire.VolumeState{}
	for _, v := range dst.Volumes {
		there[v.Name] = v
	}
	m := &volumeMove{svc: svc, from: from, to: to, sizes: map[string]int64{}}
	var taken []string
	for _, v := range src.Volumes {
		if !v.Exists {
			continue
		}
		if t := there[v.Name]; t.Exists && !t.Empty {
			taken = append(taken, v.Name)
			continue
		}
		m.volumes = append(m.volumes, v.Name)
		m.sizes[v.Name] = v.Size
	}
	if len(taken) > 0 {
		return nil, notes, &takenError{volumes: taken, msg: fmt.Sprintf("%s already has data in %s (from before volumes moved, or put there by hand), and moving %s would overwrite it; "+
			"`shift --keep-aside` moves %s's and keeps %s's under a dated name, or `shift --fresh` uses %s's as it is", to, strings.Join(taken, ", "), svc, from, to, to)}
	}
	if len(m.volumes) == 0 {
		return nil, notes, nil
	}
	return m, notes, nil
}

func volumesErr(svc, node string, err error) error {
	var fe *wire.FeatureError
	if errors.As(err, &fe) {
		return fmt.Errorf("%s has volumes: %w; or `shift --fresh` to start with %s's own volumes", svc, fe, node)
	}
	if errors.Is(err, ErrUnsupported) {
		return fmt.Errorf("%s has volumes, and %s's displacer can't move them; redeploy it, or `shift --fresh` to start with %s's own volumes", svc, node, node)
	}
	return fmt.Errorf("%s: volumes on %s: %w", svc, node, err)
}

// copyVolumes sends each volume from the source to the target: the target
// gets a one-time ticket, then the source sends over its own link to it.
// It returns the bytes copied.
func (c *Controller) copyVolumes(ctx context.Context, m *volumeMove) (int64, error) {
	src, dst := c.nodeFor(m.from), c.nodeFor(m.to)
	var total int64
	for _, v := range m.volumes {
		t0 := time.Now()
		size := m.sizes[v]
		c.event("%s: copying %s (%s) from %s to %s", m.svc, v, HumanBytes(size), m.from, m.to)
		progress := c.copyProgress(m.svc, v, size)
		tk := ticket()
		expect := wire.VolumeTransfer{Project: c.id, Volume: v, Peer: m.from, Ticket: tk,
			Size: c.volumeRequest(m.svc, v), Data: max(size, 0)}
		if err := dst.ExpectVolume(ctx, expect, progress); err != nil {
			return total, fmt.Errorf("%s: %w", m.to, err)
		}
		send := wire.VolumeTransfer{Project: c.id, Volume: v, Peer: m.to, Ticket: tk}
		res, err := src.SendVolume(ctx, send, progress)
		total += res.Bytes
		if err != nil {
			return total, err
		}
		took := time.Since(t0).Round(100 * time.Millisecond)
		if res.Wire > 0 {
			c.event("%s: copied %s (%s, %s compressed) in %s", m.svc, v, HumanBytes(res.Bytes), HumanBytes(res.Wire), took)
		} else {
			c.event("%s: copied %s (%s) in %s", m.svc, v, HumanBytes(res.Bytes), took)
		}
	}
	return total, nil
}

// copyProgress reports a copy's progress as an event every two seconds.
func (c *Controller) copyProgress(svc, volume string, size int64) func(int64) {
	last := time.Now()
	return func(n int64) {
		if time.Since(last) < 2*time.Second {
			return
		}
		last = time.Now()
		if size > 0 {
			c.event("%s: %s: %s of about %s", svc, volume, HumanBytes(n), HumanBytes(size))
		} else {
			c.event("%s: %s: %s", svc, volume, HumanBytes(n))
		}
	}
}

// removeVolumes removes volumes from a node, returning notes for the ones
// it couldn't.
func (c *Controller) removeVolumes(ctx context.Context, n string, volumes []string) []string {
	var notes []string
	for _, v := range volumes {
		if err := c.nodeFor(n).RemoveVolume(ctx, wire.VolumeParams{Project: c.id, Volume: v}); err != nil {
			notes = append(notes, fmt.Sprintf("couldn't remove volume %s from %s: %v", v, n, err))
		}
	}
	return notes
}

func ticket() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// BinaryBytes is n in the binary units an x-displacer.size is written
// in (100Mi, 1.5Gi), so a size reads as it was given.
func BinaryBytes(n int64) string {
	units := []string{"Ki", "Mi", "Gi", "Ti"}
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	f, u := float64(n)/1024, units[0]
	for _, next := range units[1:] {
		if f < 1024 {
			break
		}
		f, u = f/1024, next
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0") + u
}

// HumanBytes is n in B, kB, MB or GB, or "size unknown" when negative.
func HumanBytes(n int64) string {
	switch {
	case n < 0:
		return "size unknown"
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1000*1000:
		return fmt.Sprintf("%.1f kB", float64(n)/1000)
	case n < 1000*1000*1000:
		return fmt.Sprintf("%.1f MB", float64(n)/(1000*1000))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1000*1000*1000))
}
