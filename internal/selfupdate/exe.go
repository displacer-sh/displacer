package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// A hub and an agent on one server may run the same binary,
// /usr/local/bin/displacer. Whichever updates it, the other keeps running
// the old build from the file it opened. These are how each notices: the
// file at its path is no longer the one it started from.

// ErrExeReplaced refuses an install over a binary that changed since this
// process started: another process sharing it updated it, and this one
// should restart onto that rather than swap again.
var ErrExeReplaced = errors.New("the binary was replaced since this process started")

// WatchEvery is how often [WatchExe] looks at the binary.
const WatchEvery = 10 * time.Second

// exeID is the file at path now, or nil if it can't be read.
func exeID(path string) fs.FileInfo {
	fi, err := os.Stat(path)
	if err != nil {
		return nil
	}
	return fi
}

// replaced reports whether the file at path is no longer start, the one
// this process started from. A missing file isn't a replacement: a swap
// never leaves the path empty, so it's something else's business.
func replaced(path string, start fs.FileInfo) bool {
	if start == nil {
		return false
	}
	now := exeID(path)
	return now != nil && !os.SameFile(start, now)
}

// WatchExe calls changed once, and returns, when the file at exe stops
// being the one it was when WatchExe started. It checks every every until
// ctx ends.
func WatchExe(ctx context.Context, exe string, every time.Duration, changed func()) {
	start := exeID(exe)
	if start == nil {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if replaced(exe, start) {
			changed()
			return
		}
	}
}

// Exe is this process's binary, symlinks resolved.
func Exe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find this binary: %w", err)
	}
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", exe, err)
	}
	return real, nil
}

// CanReplace says why this process couldn't replace the binary at exe, or
// nil if it can: an update writes a file next to it and renames it over.
// A hub run as a systemd dynamic user, say, can't write /usr/local/bin.
func CanReplace(exe string) error {
	dir := filepath.Dir(exe)
	f, err := os.CreateTemp(dir, ".displacer-write-check-*")
	if err != nil {
		return fmt.Errorf("this process can't write %s", dir)
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	return nil
}
