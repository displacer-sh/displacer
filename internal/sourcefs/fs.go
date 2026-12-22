// Package sourcefs is the server's side of synced source: writing,
// listing and reading a copy of a checkout directory, through an os.Root
// on it, so no path the laptop sends and no symlink the service makes can
// reach outside the copy. It runs as displacer-source (cmd/displacer-source)
// in displacer's helper image, in a container or pod that mounts the copy,
// so the agent never reaches a volume's files itself and needs no root.
package sourcefs

import (
	"archive/tar"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Files are written as the owner of the copy's top directory, which Own
// gives the service's user.

// Rel is p as a path inside a source's volume: relative, clean, and
// not the top itself.
func Rel(p string) (string, error) {
	c := path.Clean(p)
	if p == "" || path.IsAbs(p) || c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", fmt.Errorf("path %q isn't inside the source", p)
	}
	return c, nil
}

// Owner is the uid and gid of the volume's top directory.
func Owner(root *os.Root) (int, int, error) {
	fi, err := root.Stat(".")
	if err != nil {
		return 0, 0, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, errors.New("can't read the source's owner")
	}
	return int(st.Uid), int(st.Gid), nil
}

// Write writes every file of a SourcePut archive into root, as uid
// and gid, each with its mode and modification time. A file is written
// beside its place and renamed into it, so the service never reads half a
// file. Whatever is in a file's way (a directory, a symlink) is removed.
func Write(root *os.Root, tr *tar.Reader, uid, gid int) (Written, error) {
	var out Written
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		rel, err := Rel(h.Name)
		if err != nil {
			return out, err
		}
		if err := mkdirs(root, path.Dir(rel), uid, gid); err != nil {
			return out, err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = mkdirs(root, rel, uid, gid)
		case tar.TypeSymlink:
			err = writeLink(root, rel, h.Linkname, uid, gid)
		case tar.TypeReg:
			err = writeFile(root, rel, tr, fs.FileMode(h.Mode)&fs.ModePerm, h.ModTime, uid, gid)
			out.Bytes += h.Size
		default:
			err = fmt.Errorf("%s: only files, directories and symlinks are synced", rel)
		}
		if err != nil {
			return out, err
		}
		out.Files++
	}
}

// mkdirs makes dir and its parents in root, owned by uid and gid,
// replacing a file or symlink that's in the way.
func mkdirs(root *os.Root, dir string, uid, gid int) error {
	if dir == "." || dir == "" {
		return nil
	}
	cur := ""
	for _, part := range strings.Split(dir, "/") {
		cur = path.Join(cur, part)
		fi, err := root.Lstat(cur)
		if err == nil && fi.IsDir() {
			continue
		}
		if err == nil {
			if err := root.Remove(cur); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := root.Mkdir(cur, 0o755); err != nil {
			return err
		}
		if err := root.Lchown(cur, uid, gid); err != nil {
			return err
		}
	}
	return nil
}

// clearFor removes what's at rel when it's a directory, which a file or
// symlink can't be renamed over.
func clearFor(root *os.Root, rel string) error {
	fi, err := root.Lstat(rel)
	if err == nil && fi.IsDir() {
		return root.RemoveAll(rel)
	}
	return nil
}

func writeFile(root *os.Root, rel string, r io.Reader, mode fs.FileMode, mtime time.Time, uid, gid int) error {
	tmp := path.Join(path.Dir(rel), ".dx-"+randomSuffix()+"-"+path.Base(rel))
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = root.Chmod(tmp, mode) // the umask took bits off
	}
	if err == nil {
		err = root.Lchown(tmp, uid, gid)
	}
	if err == nil {
		err = root.Chtimes(tmp, mtime, mtime)
	}
	if err == nil {
		err = clearFor(root, rel)
	}
	if err == nil {
		err = root.Rename(tmp, rel)
	}
	if err != nil {
		_ = root.Remove(tmp)
		return fmt.Errorf("%s: %w", rel, err)
	}
	return nil
}

func writeLink(root *os.Root, rel, target string, uid, gid int) error {
	if err := clearFor(root, rel); err != nil {
		return err
	}
	if err := root.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := root.Symlink(target, rel); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	return root.Lchown(rel, uid, gid)
}

func randomSuffix() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Delete removes paths from root, then each one's parent
// directories that are left empty. A path that's already gone counts as
// removed.
func Delete(root *os.Root, paths []string) (int, error) {
	n := 0
	for _, p := range paths {
		rel, err := Rel(p)
		if err != nil {
			return n, err
		}
		if err := root.RemoveAll(rel); err != nil {
			return n, fmt.Errorf("%s: %w", rel, err)
		}
		n++
		for d := path.Dir(rel); d != "."; d = path.Dir(d) {
			if root.Remove(d) != nil { // not empty, or already gone
				break
			}
		}
	}
	return n, nil
}

// List calls emit for every file and symlink in root, leaving out
// directories named in skip, wherever they are.
func List(root *os.Root, skip []string, emit func(Entry) error) error {
	return fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == "." {
				return err
			}
			return nil // gone since it was listed
		}
		if d.IsDir() {
			if p != "." && slices.Contains(skip, d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		e := Entry{Path: p, Size: fi.Size(), MTime: fi.ModTime().UnixNano(), Mode: uint32(fi.Mode().Perm())}
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			e.Mode |= ModeSymlink
			if e.Link, err = root.Readlink(p); err != nil {
				return nil
			}
		case !fi.Mode().IsRegular():
			return nil // sockets, fifos: nothing to sync
		}
		return emit(e)
	})
}

// Tar writes paths from root to tw: files with their mode and
// modification time, symlinks as links. One that's gone, or isn't a file
// or symlink, is left out: the caller's list says what's there.
func Tar(root *os.Root, paths []string, tw *tar.Writer) error {
	for _, p := range paths {
		rel, err := Rel(p)
		if err != nil {
			return err
		}
		fi, err := root.Lstat(rel)
		if err != nil {
			continue
		}
		h := &tar.Header{Name: rel, Mode: int64(fi.Mode().Perm()), ModTime: fi.ModTime(), Format: tar.FormatPAX}
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			h.Typeflag = tar.TypeSymlink
			if h.Linkname, err = root.Readlink(rel); err != nil {
				continue
			}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
		case fi.Mode().IsRegular():
			if err := tarFile(root, rel, h, tw); err != nil {
				return err
			}
		}
	}
	return nil
}

// tarFile writes one regular file. Its size is what's read, so a file
// that changes while it's sent doesn't break the archive.
func tarFile(root *os.Root, rel string, h *tar.Header, tw *tar.Writer) error {
	f, err := root.Open(rel)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	h.Typeflag, h.Size = tar.TypeReg, int64(len(b))
	if err := tw.WriteHeader(h); err != nil {
		return err
	}
	_, err = tw.Write(b)
	return err
}
