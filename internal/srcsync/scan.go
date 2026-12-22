// Package srcsync keeps a copy of a directory of the laptop's checkout in
// a volume on another node, for a service that bind-mounts the directory
// and runs there. The checkout is the source of truth: changes go to the
// copy, and a run waits until the copy has every change saved before it
// started. Changes the service makes to files git would see come back
// after a run, where the checkout's copy hasn't changed meanwhile.
package srcsync

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"displacer.sh/displacer/internal/wire"
)

// ListSkip is the directories listing a copy leaves out, wherever they
// are: git's own, and dependencies and caches the service makes, which
// can hold a great many files and come back only if git sees them, which
// it seldom does. What's synced is what Scan finds, whatever its names.
var ListSkip = []string{".git", "node_modules", ".venv", "target", "_build", "deps", ".gradle", "__pycache__", ".pytest_cache"}

// Stat is what a sync compares a file by. Mode is its permission bits,
// with wire.ModeSymlink for a symlink, whose target is Link.
type Stat struct {
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"` // Unix nanoseconds
	Mode  uint32 `json:"mode"`
	Link  string `json:"link,omitempty"`
}

// statOf is fi as a Stat.
func statOf(fi fs.FileInfo, link string) Stat {
	st := Stat{Size: fi.Size(), MTime: fi.ModTime().UnixNano(), Mode: uint32(fi.Mode().Perm())}
	if fi.Mode()&fs.ModeSymlink != 0 {
		st.Mode |= wire.ModeSymlink
		st.Link, st.Size = link, 0
	}
	return st
}

// entryStat is a copy's file as a Stat.
func entryStat(e wire.SourceEntry) Stat {
	st := Stat{Size: e.Size, MTime: e.MTime, Mode: e.Mode, Link: e.Link}
	if st.Mode&wire.ModeSymlink != 0 {
		st.Size = 0
	}
	return st
}

// lstat is the Stat of dir's file rel, and whether it's a file or symlink
// that's there.
func lstat(dir, rel string) (Stat, bool) {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	fi, err := os.Lstat(p)
	if err != nil {
		return Stat{}, false
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		link, err := os.Readlink(p)
		if err != nil {
			return Stat{}, false
		}
		return statOf(fi, link), true
	case fi.Mode().IsRegular():
		return statOf(fi, ""), true
	}
	return Stat{}, false
}

// Scan is the files of dir that git would see: tracked ones, and
// untracked ones it doesn't ignore, by their path relative to dir. Tracked
// files that are gone are left out.
// dir must be in a git checkout. For this repo it takes about 20 ms.
func Scan(ctx context.Context, dir string) (map[string]Stat, error) {
	out, err := git(ctx, dir, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	files := map[string]Stat{}
	for rel := range strings.SplitSeq(string(out), "\x00") {
		if rel == "" {
			continue
		}
		if _, seen := files[rel]; seen {
			continue // a file in conflict is listed once per stage
		}
		if st, ok := lstat(dir, rel); ok {
			files[rel] = st
		}
	}
	return files, nil
}

// Tracked reports whether dir holds any file git tracks: a directory of
// source, not data that happens to be in the project.
func Tracked(ctx context.Context, dir string) bool {
	out, err := git(ctx, dir, nil, "ls-files", "-z", "--cached", "--", ".")
	return err == nil && len(out) > 0
}

// ignored is the paths of rels, relative to dir, that git ignores.
func ignored(ctx context.Context, dir string, rels []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(rels) == 0 {
		return out, nil
	}
	in := []byte(strings.Join(rels, "\x00") + "\x00")
	b, err := git(ctx, dir, in, "check-ignore", "-z", "--stdin")
	if err != nil {
		return nil, err
	}
	for p := range strings.SplitSeq(string(b), "\x00") {
		if p != "" {
			out[p] = true
		}
	}
	return out, nil
}

// git runs git in dir with stdin. check-ignore's exit status 1, nothing
// ignored, isn't an error.
func git(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ee, ok := err.(*exec.ExitError); ok && args[0] == "check-ignore" && ee.ExitCode() == 1 {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("git %s in %s: %w: %s", args[0], dir, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
