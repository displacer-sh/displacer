package trust

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// keyFile is a Key on disk: format version 1, the Ed25519 seed and the
// X25519 private key.
type keyFile struct {
	Version int    `json:"version"`
	Sign    []byte `json:"sign"`
	Box     []byte `json:"box"`
}

// LoadOrCreateKey reads the key at path, or makes one and writes it there
// with mode 0600 if there is none. It refuses a key file that isn't a
// regular file (a symlink included) or that its group or others may read
// or write. If another process creates the file at the same moment, both
// end up with the key that reached the disk first.
func LoadOrCreateKey(path string) (Key, error) {
	k, err := loadKey(path)
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return k, err
	}
	k, err = NewKey()
	if err != nil {
		return Key{}, err
	}
	switch err := writeKey(path, k); {
	case err == nil:
		return k, nil
	case errors.Is(err, fs.ErrExist):
		return loadKey(path)
	default:
		return Key{}, err
	}
}

// loadKey reads and checks the key file at path. An error for a missing
// file wraps fs.ErrNotExist.
func loadKey(path string) (Key, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return Key{}, fmt.Errorf("trust: key file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Key{}, fmt.Errorf("trust: key file %s is not a regular file", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return Key{}, fmt.Errorf("trust: key file %s is readable by others (mode %04o); it must be 0600", path, info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Key{}, fmt.Errorf("trust: key file: %w", err)
	}
	var f keyFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Key{}, fmt.Errorf("trust: key file %s is not valid", path)
	}
	if f.Version != 1 {
		return Key{}, fmt.Errorf("trust: key file %s has unknown version %d", path, f.Version)
	}
	k, err := keyFromBytes(f.Sign, f.Box)
	if err != nil {
		return Key{}, fmt.Errorf("trust: key file %s: %w", path, err)
	}
	return k, nil
}

// writeKey writes k to path, failing with fs.ErrExist if path exists. It
// writes a temporary file first and links it into place, so a reader never
// sees half a key.
func writeKey(path string, k Key) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("trust: key directory: %w", err)
	}
	data, err := json.Marshal(keyFile{Version: 1, Sign: k.sign.Seed(), Box: k.box.Bytes()})
	if err != nil {
		return fmt.Errorf("trust: encode key: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".key-*")
	if err != nil {
		return fmt.Errorf("trust: write key: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("trust: write key: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("trust: write key: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("trust: write key: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("trust: write key: %w", err)
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return err
		}
		return fmt.Errorf("trust: write key: %w", err)
	}
	return syncDir(dir)
}

// syncDir makes a new directory entry durable.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("trust: sync %s: %w", dir, err)
	}
	defer func() { _ = d.Close() }()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("trust: sync %s: %w", dir, err)
	}
	return nil
}
