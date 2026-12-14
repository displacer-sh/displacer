package selfupdate

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// download fetches the plan's binary next to the running one (so the swap
// is a rename on one filesystem) and checks its size and sha256. It returns
// the temporary file, executable, or removes it and fails.
func (u *Updater) download(ctx context.Context, p Plan) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(u.o.Exe), ".displacer-update-*")
	if err != nil {
		return "", fmt.Errorf("can't write next to %s: %w", u.o.Exe, err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	h := sha256.New()
	limit := int64(maxBinary)
	if p.Artifact.Size > 0 {
		limit = min(limit, p.Artifact.Size)
	}
	if err := u.get(ctx, p.URL, limit, io.MultiWriter(f, h)); err != nil {
		return "", fmt.Errorf("download %s: %w", p.Manifest.Version, err)
	}
	want, _ := hex.DecodeString(p.Artifact.SHA256) // Decide checked it's 32 bytes
	if got := h.Sum(nil); subtle.ConstantTimeCompare(got, want) != 1 {
		return "", fmt.Errorf("download %s: sha256 %x, but the signed manifest says %s", p.Manifest.Version, got, p.Artifact.SHA256)
	}
	if err := f.Chmod(0o755); err != nil {
		return "", fmt.Errorf("download %s: %w", p.Manifest.Version, err)
	}
	if err := f.Sync(); err != nil {
		return "", fmt.Errorf("download %s: %w", p.Manifest.Version, err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("download %s: %w", p.Manifest.Version, err)
	}
	ok = true
	return f.Name(), nil
}

// swap puts the new binary at exe and keeps the old one at prev. exe is
// never missing: prev is a hard link (or a copy) of it, and the new binary
// replaces it with one atomic rename.
func swap(exe, prev, next string) error {
	if err := os.Remove(prev); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Link(exe, prev); err != nil {
		if err := copyFile(exe, prev); err != nil {
			return fmt.Errorf("keep the old binary at %s: %w", prev, err)
		}
	}
	if err := os.Rename(next, exe); err != nil {
		return fmt.Errorf("install the new binary at %s: %w", exe, err)
	}
	syncDir(filepath.Dir(exe))
	return nil
}

// rollback puts the binary kept at p.Prev back at p.Exe.
func rollback(p Pending) error {
	if err := os.Rename(p.Prev, p.Exe); err != nil {
		return fmt.Errorf("roll back to %s: %w", p.From, err)
	}
	syncDir(filepath.Dir(p.Exe))
	return nil
}

// copyFile copies src to a new executable file at dst, for when a hard
// link isn't possible.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// syncDir makes a rename in dir durable, as far as the filesystem allows.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}

// lock holds update.lock in dir, so the agent's own check and a manual
// `displacer agent update` never swap at once. The returned func closes the
// file, which releases the lock.
func lock(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "update.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errors.New("another update is running here")
	}
	return func() { _ = f.Close() }, nil
}

// Preflight runs bin with `agent update --preflight` and args, and returns
// the version it prints ("displacer 0.2.0 (abc1234, ...)"). The new binary
// loads this agent's settings that way, so one that can't read them never
// gets swapped in.
func Preflight(ctx context.Context, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append([]string{"agent", "update", "--preflight"}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	f := strings.Fields(string(out))
	if len(f) < 2 || f[0] != "displacer" {
		return "", fmt.Errorf("unexpected output: %q", strings.TrimSpace(string(out)))
	}
	return f[1], nil
}

// preflight is [Preflight] with no extra arguments: the default for
// [Options.Preflight].
func preflight(ctx context.Context, bin string) (string, error) { return Preflight(ctx, bin) }
