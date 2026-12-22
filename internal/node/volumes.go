package node

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// ticketTTL is how long a node waits for a volume it was told to expect.
const ticketTTL = 10 * time.Minute

// Progress is told the bytes copied so far.
type Progress func(bytes int64)

// ticketBook is the volumes a node expects: ticket -> who sends what.
type ticketBook struct {
	mu sync.Mutex
	m  map[string]ticket
}

// ticket is one volume a node expects, until it expires.
type ticket struct {
	t        wire.VolumeTransfer
	expires  time.Time
	progress Progress
}

// add books t, dropping expired tickets as it goes.
func (b *ticketBook) add(t wire.VolumeTransfer, progress Progress, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string]ticket{}
	}
	for k, v := range b.m {
		if now.After(v.expires) {
			delete(b.m, k)
		}
	}
	b.m[t.Ticket] = ticket{t: t, expires: now.Add(ticketTTL), progress: progress}
}

// take uses up a ticket: it must exist, not have expired, and match the
// sender and volume exactly.
func (b *ticketBook) take(from string, p wire.VolumeParams, now time.Time) (ticket, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, ok := b.m[p.Ticket]
	if !ok || p.Ticket == "" || now.After(t.expires) {
		return ticket{}, errors.New("no such volume ticket")
	}
	if t.t.Peer != from || t.t.Project != p.Project || t.t.Volume != p.Volume {
		return ticket{}, errors.New("volume ticket is for another transfer")
	}
	delete(b.m, p.Ticket)
	return t, nil
}

// checkVolume keeps volume operations to a project's own volumes.
func checkVolume(project, volume string) error {
	if project == "" || !strings.HasPrefix(volume, "dx_"+project+"_") {
		return fmt.Errorf("volume %q isn't one of project %q's", volume, project)
	}
	return nil
}

// Volumes reports this node's engine and the state of a project's volumes.
// Sizes are only for progress, so failing to read them isn't an error. A
// size comes from the engine's disk usage, else from inspecting the volume
// (Kubernetes measures then), else from measuring it. Some engines, such
// as OrbStack, report 0 for a volume that holds data, so that's measured
// too.
func (r *Runtime) Volumes(ctx context.Context, p wire.VolumesParams) (wire.VolumesInfo, error) {
	var out wire.VolumesInfo
	id, err := r.Engine.ID(ctx)
	if err != nil {
		return out, err
	}
	out.Engine = id
	if in, err := r.Engine.Info(ctx); err == nil {
		out.Arch = in.Arch
	}
	sizes, err := r.Engine.VolumeSizes(ctx)
	if err != nil {
		r.opts.Log.Debug("volume sizes", "err", err)
	}
	for _, v := range p.Volumes {
		if err := checkVolume(p.Project, v); err != nil {
			return out, err
		}
		st, err := r.Engine.VolumeInspect(ctx, v)
		if err != nil {
			return out, fmt.Errorf("volume %s: %w", v, err)
		}
		size, ok := sizes[v]
		if !ok && st.Size >= 0 {
			size, ok = st.Size, true
		}
		if !ok || (size == 0 && st.Exists && !st.Empty) {
			size = r.measure(ctx, v, st)
		}
		out.Volumes = append(out.Volumes, wire.VolumeState{Name: v, Exists: st.Exists, Empty: st.Empty, Size: size})
	}
	return out, nil
}

// measure is a volume's size when the engine's disk usage left it out:
// measured if the engine can, else -1 (unknown). An empty volume is 0.
func (r *Runtime) measure(ctx context.Context, v string, st engine.VolumeState) int64 {
	if !st.Exists || st.Empty {
		return 0
	}
	m, ok := r.Engine.(engine.VolumeMeasurer)
	if !ok {
		return -1
	}
	n, err := m.VolumeMeasure(ctx, v)
	if err != nil {
		r.opts.Log.Warn("measuring a volume", "volume", v, "err", err)
		return -1
	}
	return n
}

// ExpectVolume lets t.Peer send this node volume t.Volume once, with
// ticket t.Ticket. progress, if set, hears how much has arrived.
func (r *Runtime) ExpectVolume(t wire.VolumeTransfer, progress Progress) error {
	if err := checkVolume(t.Project, t.Volume); err != nil {
		return err
	}
	if t.Ticket == "" || t.Peer == "" {
		return errors.New("a volume transfer needs a ticket and a peer")
	}
	r.tickets.add(t, progress, time.Now())
	return nil
}

// ReceiveVolume fills a volume from an archive that node `from` sends,
// if it holds a ticket for it.
func (r *Runtime) ReceiveVolume(ctx context.Context, from string, p wire.VolumeParams, archive io.Reader) (wire.VolumeCopied, error) {
	t, err := r.tickets.take(from, p, time.Now())
	if err != nil {
		return wire.VolumeCopied{}, err
	}
	sent := &counter{r: wire.Unframe(archive)}
	archive, release, err := decompress(sent, p.Encoding)
	if err != nil {
		return wire.VolumeCopied{}, fmt.Errorf("volume %s: %w", p.Volume, err)
	}
	defer release()
	if t.progress != nil {
		archive = &progressReader{r: archive, f: t.progress}
	}
	v := engine.NewVolume{Labels: map[string]string{LabelProject: p.Project, LabelNode: r.Name}, Size: t.t.Size, Data: t.t.Data}
	n, err := r.Engine.VolumeImport(ctx, r.netName(p.Project), p.Volume, v, archive)
	res := wire.VolumeCopied{Bytes: n}
	if p.Encoding != "" {
		res.Wire = sent.n
	}
	if err != nil {
		return res, fmt.Errorf("volume %s: %w", p.Volume, err)
	}
	r.opts.Log.Info("received volume", "volume", p.Volume, "from", from, "bytes", n, "wire_bytes", res.Wire)
	return res, nil
}

// SendVolume sends one of this node's volumes to node t.Peer, which must
// expect it with t.Ticket. progress, if set, hears how much has gone. The
// receiver is told the project and volume by the owner's own names, as it
// scopes them itself.
func (r *Runtime) SendVolume(ctx context.Context, t wire.VolumeTransfer, progress Progress) (wire.VolumeCopied, error) {
	var out wire.VolumeCopied
	if err := checkVolume(t.Project, t.Volume); err != nil {
		return out, err
	}
	if r.opts.Session == nil {
		return out, errors.New("this node can't send volumes")
	}
	peer, err := r.opts.Session(ctx, t.Peer)
	if err != nil {
		return out, err
	}
	rc, err := r.Engine.VolumeExport(ctx, t.Volume)
	if err != nil {
		return out, fmt.Errorf("volume %s: %w", t.Volume, err)
	}
	var body io.Reader = rc
	if progress != nil {
		body = &progressReader{r: rc, f: progress}
	}
	encoding := ""
	if peer.Has(wire.FeatVolumeZstd) {
		zc := compress(body)
		// The export closes first: the compressor may be waiting on it.
		defer func() { _ = zc.Close() }()
		body, encoding = zc, wire.EncodingZstd
	}
	defer func() { _ = rc.Close() }()
	body = wire.Frame(body)
	r.opts.Log.Info("sending volume", "volume", t.Volume, "to", t.Peer, "encoding", encoding)
	o, project := r.unscope(t.Project)
	vp := wire.VolumeParams{Project: project, Volume: r.unscopeVolume(t.Project, t.Volume), Ticket: t.Ticket, Owner: o, Encoding: encoding}
	err = peer.Send(ctx, wire.OpVolumeIn, vp, body, &out)
	if err != nil {
		return out, fmt.Errorf("send volume %s to %s: %w", t.Volume, t.Peer, err)
	}
	return out, nil
}

// RemoveVolume removes one of a project's volumes from this node.
func (r *Runtime) RemoveVolume(ctx context.Context, p wire.VolumeParams) error {
	if err := checkVolume(p.Project, p.Volume); err != nil {
		return err
	}
	r.opts.Log.Info("remove volume", "volume", p.Volume)
	return r.Engine.VolumeRemove(ctx, p.Volume)
}

// RenameVolume keeps one of a project's volumes under another of its
// names: Docker can't rename, so it copies, then removes the old one. A
// volume that isn't there is nothing to keep. A copy an earlier attempt
// left part way is started over. The new volume is given room for what the
// old one holds, where the engine sizes volumes.
func (r *Runtime) RenameVolume(ctx context.Context, p wire.VolumeRename) error {
	if err := checkVolume(p.Project, p.Volume); err != nil {
		return err
	}
	if err := checkVolume(p.Project, p.To); err != nil {
		return err
	}
	exists, err := r.Engine.VolumeExists(ctx, p.Volume)
	if err != nil || !exists {
		return err
	}
	if err := r.Engine.VolumeRemove(ctx, p.To); err != nil {
		return fmt.Errorf("volume %s: %w", p.To, err)
	}
	v := engine.NewVolume{Labels: map[string]string{LabelProject: p.Project, LabelNode: r.Name}, Data: -1}
	if st, err := r.Engine.VolumeInspect(ctx, p.Volume); err == nil {
		v.Data = st.Size
	}
	rc, err := r.Engine.VolumeExport(ctx, p.Volume)
	if err != nil {
		return fmt.Errorf("volume %s: %w", p.Volume, err)
	}
	_, err = r.Engine.VolumeImport(ctx, r.netName(p.Project), p.To, v, rc)
	_ = rc.Close() // the export's helper holds the volume until then
	if err != nil {
		return fmt.Errorf("volume %s: %w", p.To, err)
	}
	r.opts.Log.Info("kept volume", "volume", p.Volume, "as", p.To)
	return r.Engine.VolumeRemove(ctx, p.Volume)
}

// progressReader reports the running total of bytes read, at most every
// half second, and once more at the end.
type progressReader struct {
	r    io.Reader
	f    Progress
	n    int64
	last time.Time
}

// Read reads from the underlying reader and reports progress.
func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	total := p.n
	if now := time.Now(); err != nil || now.Sub(p.last) >= 500*time.Millisecond {
		p.last = now
		p.f(total)
	}
	return n, err
}

// volumeOptions is how the engine makes each volume a spec names a
// driver, driver_opts or labels for; nil if it names none.
func volumeOptions(m map[string]wire.VolumeOptions) map[string]engine.VolumeOptions {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]engine.VolumeOptions, len(m))
	for k, o := range m {
		out[k] = engine.VolumeOptions(o)
	}
	return out
}
