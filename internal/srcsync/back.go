package srcsync

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// ReturnSuffix is added to the name of a file the service changed when
// the checkout's copy changed too: the checkout's stays where it is, and
// the service's is written beside it.
const ReturnSuffix = ".displacer-return"

// Returned is what a run changed that came back to the checkout.
type Returned struct {
	// Written and Deleted are paths changed in the checkout as the run
	// left them in the copy.
	Written []string
	Deleted []string
	// Beside is paths the run changed whose checkout copy changed too:
	// the run's is at path+ReturnSuffix.
	Beside []string
}

// Empty reports whether nothing came back.
func (r Returned) Empty() bool {
	return len(r.Written) == 0 && len(r.Deleted) == 0 && len(r.Beside) == 0
}

// Return brings back what the service changed in the copy that git would
// see: changed tracked files, new files git doesn't ignore, and removed
// ones. That's what a run on the laptop would have left in the checkout:
// snapshots, golden files, formatting, a lockfile. Output git ignores
// (coverage, caches, builds) stays in the copy. A file changed in the
// checkout since it was sent keeps its checkout copy, and the service's
// is written beside it.
func (r *Replica) Return(ctx context.Context) (Returned, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out Returned
	if r.sent == nil {
		return out, nil // never synced: nothing ran in it
	}
	entries, err := r.remote.List(ctx, ListSkip)
	if err != nil {
		return out, err
	}
	there := map[string]Stat{}
	var changed, added []string
	for _, e := range entries {
		st := entryStat(e)
		there[e.Path] = st
		if strings.HasPrefix(filepath.Base(e.Path), ".dx-") {
			continue // a node's file on its way in
		}
		s, ok := r.sent[e.Path]
		switch {
		case !ok:
			added = append(added, e.Path)
		case s.Remote != st:
			changed = append(changed, e.Path)
		}
	}
	ign, err := ignored(ctx, r.dir, added)
	if err != nil {
		return out, err
	}
	added = slices.DeleteFunc(added, func(p string) bool { return ign[p] })
	var removed []string
	for p := range r.sent {
		if _, ok := there[p]; !ok {
			removed = append(removed, p)
		}
	}
	// Every write into the checkout goes through root, so a path the copy
	// names can't follow a symlink out of the checkout directory.
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return out, err
	}
	defer func() { _ = root.Close() }()
	fetch := append(changed, added...)
	slices.Sort(fetch)
	if len(fetch) > 0 {
		if err := r.fetch(ctx, root, fetch, there, &out); err != nil {
			return out, err
		}
	}
	slices.Sort(removed)
	for _, p := range removed {
		if cur, ok := lstat(r.dir, p); ok && cur == r.sent[p].Local {
			if err := root.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return out, err
			}
			out.Deleted = append(out.Deleted, p)
		}
		// A checkout copy that changed meanwhile stays, and goes back.
		delete(r.sent, p)
	}
	if out.Empty() {
		return out, nil
	}
	return out, r.save()
}

// fetch gets paths from the copy and writes each into the checkout, or
// beside the checkout's copy when that changed since it was sent.
func (r *Replica) fetch(ctx context.Context, root *os.Root, paths []string, there map[string]Stat, out *Returned) error {
	pr, pw := io.Pipe()
	got := make(chan error, 1)
	go func() {
		err := r.remote.Get(ctx, paths, pw)
		_ = pw.CloseWithError(err)
		got <- err
	}()
	tr := tar.NewReader(pr)
	var werr error
	for werr == nil {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			werr = err
			break
		}
		werr = r.bringBack(root, h, tr, there[h.Name], out)
	}
	_ = pr.CloseWithError(errors.New("stopped"))
	if err := <-got; werr == nil {
		werr = err
	}
	return werr
}

// bringBack writes one file from the copy into the checkout.
func (r *Replica) bringBack(root *os.Root, h *tar.Header, body io.Reader, remote Stat, out *Returned) error {
	rel, err := checkRel(h.Name)
	if err != nil {
		return err
	}
	s, wasSent := r.sent[rel]
	cur, exists := lstat(r.dir, rel)
	target := rel
	unchanged := (wasSent && exists && cur == s.Local) || (!wasSent && !exists)
	if !unchanged {
		target = rel + ReturnSuffix
	}
	if d := path.Dir(target); d != "." {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	switch h.Typeflag {
	case tar.TypeSymlink:
		_ = root.Remove(target)
		if err := root.Symlink(h.Linkname, target); err != nil {
			return err
		}
	case tar.TypeReg:
		if err := writeLocal(root, target, body, fs.FileMode(h.Mode)&fs.ModePerm, h); err != nil {
			return err
		}
	default:
		return nil
	}
	if !unchanged {
		out.Beside = append(out.Beside, rel)
		r.sent[rel] = sent{Local: s.Local, Remote: remote} // reported once
		return nil
	}
	st, _ := lstat(r.dir, rel)
	r.sent[rel] = sent{Local: st, Remote: remote}
	out.Written = append(out.Written, rel)
	return nil
}

// writeLocal writes a file beside p and renames it into place, with the
// copy's mode and modification time, so the next sync sees it unchanged.
func writeLocal(root *os.Root, rel string, body io.Reader, mode fs.FileMode, h *tar.Header) error {
	tmp := path.Join(path.Dir(rel), ".displacer-"+randomName()+"-"+path.Base(rel))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Chmod(tmp, mode)
	}
	if err == nil {
		err = root.Chtimes(tmp, h.ModTime, h.ModTime)
	}
	if err == nil {
		err = root.Rename(tmp, rel)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}

func randomName() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// checkRel refuses a path from the copy that would land outside the
// checkout directory.
func checkRel(p string) (string, error) {
	c := filepath.ToSlash(filepath.Clean(filepath.FromSlash(p)))
	if p == "" || filepath.IsAbs(p) || c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("the copy sent a path outside it: %q", p)
	}
	return c, nil
}
