package srcsync

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/wire"
)

// Remote is the node that holds a copy: OpSource's three actions.
type Remote interface {
	// Put writes archive's files into the copy, then removes del.
	Put(ctx context.Context, archive io.Reader, del []string) (wire.SourceWritten, error)
	// List is every file in the copy, leaving out directories named skip.
	List(ctx context.Context, skip []string) ([]wire.SourceEntry, error)
	// Get writes a tar archive of paths in the copy to w.
	Get(ctx context.Context, paths []string, w io.Writer) error
}

// sent is what a sync knows of one file: how it was in the checkout when
// it was last sent or brought back, and how it is in the copy.
type sent struct {
	Local  Stat `json:"local"`
	Remote Stat `json:"remote"`
}

// Replica is one directory of the checkout and its copy on a node. Its
// methods may be called from many goroutines: one sync runs at a time.
type Replica struct {
	dir    string
	remote Remote
	state  string // where what was sent is kept between daemon runs; "" keeps nothing

	mu   sync.Mutex
	sent map[string]sent // nil until the first sync
	last Status
}

// New is the copy on remote of checkout directory dir. state is a file
// that keeps what was sent across restarts, or "".
func New(dir string, remote Remote, state string) *Replica {
	return &Replica{dir: dir, remote: remote, state: state}
}

// Status is how a copy stood after its last sync.
type Status struct {
	// Synced is when the copy last had every change, zero if never.
	Synced time.Time `json:"synced,omitzero"`
	// Sent is how many files the last sync sent or removed.
	Sent int `json:"sent"`
	// Error is why the last sync failed, "" if it didn't.
	Error string `json:"error,omitempty"`
}

// Status is how the copy stood after its last sync.
func (r *Replica) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

// Synced is a sync's outcome.
type Synced struct {
	Sent    int // files written
	Deleted int
	Bytes   int64
	Took    time.Duration
}

// Sync sends the checkout's changes to the copy and returns once the node
// has written them all: anything run in the copy afterwards sees every
// change saved before Sync began. A change the service made to a file is
// kept until that file changes in the checkout.
func (r *Replica) Sync(ctx context.Context) (Synced, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t0 := time.Now()
	res, err := r.sync(ctx)
	res.Took = time.Since(t0)
	if err != nil {
		r.last.Error = err.Error()
		return res, err
	}
	r.last = Status{Synced: t0, Sent: res.Sent + res.Deleted}
	return res, nil
}

func (r *Replica) sync(ctx context.Context) (Synced, error) {
	files, err := Scan(ctx, r.dir)
	if err != nil {
		return Synced{}, err
	}
	if r.sent == nil {
		if err := r.reconcile(ctx, files); err != nil {
			return Synced{}, err
		}
	}
	var changed, deleted []string
	for p, st := range files {
		if s, ok := r.sent[p]; !ok || s.Local != st {
			changed = append(changed, p)
		}
	}
	for p := range r.sent {
		if _, ok := files[p]; !ok {
			deleted = append(deleted, p)
		}
	}
	if len(changed) == 0 && len(deleted) == 0 {
		return Synced{}, nil
	}
	res, err := r.send(ctx, changed, deleted)
	if serr := r.save(); err == nil {
		err = serr
	}
	return res, err
}

// reconcile learns what the copy already has, on the first sync since the
// daemon started: files the same in the checkout and the copy count as
// sent. A file the service changed since it was last sent, while the
// checkout's stayed as it was, stays as the service left it. A file gone
// from the checkout that the last run sent is removed from the copy.
func (r *Replica) reconcile(ctx context.Context, files map[string]Stat) error {
	kept := r.load()
	entries, err := r.remote.List(ctx, ListSkip)
	if err != nil {
		return err
	}
	there := make(map[string]Stat, len(entries))
	for _, e := range entries {
		there[e.Path] = entryStat(e)
	}
	r.sent = map[string]sent{}
	for p, st := range files {
		rs, ok := there[p]
		switch k, wasSent := kept[p]; {
		case ok && rs == st:
			r.sent[p] = sent{Local: st, Remote: rs}
		case ok && wasSent && k.Local == st:
			r.sent[p] = k // the service changed it: it comes back after a run
		}
	}
	for p, k := range kept {
		if _, inCheckout := files[p]; !inCheckout {
			if _, ok := there[p]; ok {
				r.sent[p] = k // gone from the checkout: the sync removes it
			}
		}
	}
	return nil
}

// batchBytes and batchFiles bound one Put, so a first copy of a large
// tree goes in steps that each say how far it got.
const (
	batchBytes = 32 << 20
	batchFiles = 4000
)

// send writes changed and removes deleted, in batches.
func (r *Replica) send(ctx context.Context, changed, deleted []string) (Synced, error) {
	var res Synced
	for len(changed) > 0 || deleted != nil {
		n, size := 0, int64(0)
		for n < len(changed) && n < batchFiles && size < batchBytes {
			if st, ok := lstat(r.dir, changed[n]); ok {
				size += st.Size
			}
			n++
		}
		batch := changed[:n]
		changed = changed[n:]
		w, err := r.put(ctx, batch, deleted)
		res.Sent += w.Files
		res.Bytes += w.Bytes
		res.Deleted += w.Deleted
		if err != nil {
			return res, err
		}
		for _, p := range deleted {
			delete(r.sent, p)
		}
		deleted = nil
	}
	return res, nil
}

// put sends one batch: it tars paths, recording each file's Stat as read,
// so a file changed while it's sent goes again on the next sync.
func (r *Replica) put(ctx context.Context, paths, del []string) (wire.SourceWritten, error) {
	pr, pw := io.Pipe()
	read := make(map[string]Stat, len(paths))
	go func() {
		tw := tar.NewWriter(pw)
		err := writeTar(tw, r.dir, paths, read)
		if err == nil {
			err = tw.Close()
		}
		_ = pw.CloseWithError(err)
	}()
	w, err := r.remote.Put(ctx, pr, del)
	_ = pr.CloseWithError(errors.New("stopped"))
	if err != nil {
		return w, err
	}
	for p, st := range read {
		r.sent[p] = sent{Local: st, Remote: st}
	}
	return w, nil
}

// writeTar writes dir's files paths to tw, noting the Stat of each as it
// was read. One that's gone since the scan is left out: the next sync
// removes it.
func writeTar(tw *tar.Writer, dir string, paths []string, read map[string]Stat) error {
	for _, rel := range paths {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		fi, err := os.Lstat(p)
		if err != nil {
			continue
		}
		h := &tar.Header{Name: rel, Mode: int64(fi.Mode().Perm()), ModTime: fi.ModTime(), Format: tar.FormatPAX}
		if fi.Mode()&fs.ModeSymlink != 0 {
			link, err := os.Readlink(p)
			if err != nil {
				continue
			}
			h.Typeflag, h.Linkname = tar.TypeSymlink, link
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			read[rel] = statOf(fi, link)
			continue
		}
		if !fi.Mode().IsRegular() {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		h.Typeflag, h.Size = tar.TypeReg, int64(len(b))
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(b); err != nil {
			return err
		}
		st := statOf(fi, "")
		st.Size = int64(len(b))
		read[rel] = st
	}
	return nil
}

// stateFile is what's kept of a copy between daemon runs.
type stateFile struct {
	Files map[string]sent `json:"files"`
}

// load reads what was sent before the daemon last stopped; nil if
// nothing was kept or it can't be read.
func (r *Replica) load() map[string]sent {
	if r.state == "" {
		return nil
	}
	var f stateFile
	if ok, err := statefile.V1.Load(r.state, &f); !ok || err != nil {
		return nil
	}
	return f.Files
}

// save keeps what was sent, for the next daemon run.
func (r *Replica) save() error {
	if r.state == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.state), 0o755); err != nil {
		return err
	}
	if err := statefile.V1.Save(r.state, stateFile{Files: r.sent}, 0o644); err != nil {
		return fmt.Errorf("keeping what was synced: %w", err)
	}
	return nil
}
