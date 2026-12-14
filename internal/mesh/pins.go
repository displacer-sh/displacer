package mesh

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"displacer.sh/displacer/internal/statefile"
)

// Pins remembers which certificate each node name first registered with
// on a hub. A node that comes back with a pinned name is admitted by its
// certificate alone, and no other certificate may take the name until it's
// released with `hub forget`.
type Pins interface {
	// Pin accepts fp for name if name is new (and records it) or already
	// pinned to fp.
	Pin(name, fp string) error
	// Fingerprint is the certificate name is pinned to, or "".
	Fingerprint(name string) (string, error)
}

// FilePins keeps pins in a JSON file. It is safe for concurrent use in
// one process.
type FilePins struct {
	path string
	mu   sync.Mutex
}

// NewFilePins keeps pins at path. A missing file has no pins.
func NewFilePins(path string) *FilePins { return &FilePins{path: path} }

// Pin implements Pins. It refuses another certificate for a pinned name,
// with an error that says how to release the name.
func (f *FilePins) Pin(name, fp string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.load()
	if err != nil {
		return err
	}
	if old, ok := m[name]; ok {
		if old != fp {
			return fmt.Errorf("node name %q is registered with another certificate; if that machine was rebuilt, run `displacer hub forget %s` on the hub", name, name)
		}
		return nil
	}
	m[name] = fp
	return f.save(m)
}

// load reads the pins; no file is none.
func (f *FilePins) load() (map[string]string, error) {
	m := map[string]string{}
	if _, err := statefile.StringMapV1.Load(f.path, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// save writes the pins, readable only by this user. f.mu is held.
func (f *FilePins) save(m map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	return statefile.StringMapV1.Save(f.path, m, 0o600)
}

// Fingerprint implements Pins: the certificate a name is pinned to, or "".
func (f *FilePins) Fingerprint(name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.load()
	if err != nil {
		return "", err
	}
	return m[name], nil
}

// Forget drops a name's pin, so the next node to register with that name
// (a rebuilt machine, with a new certificate) takes it. It reports whether
// the name was pinned.
func (f *FilePins) Forget(name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.load()
	if err != nil {
		return false, err
	}
	if _, ok := m[name]; !ok {
		return false, nil
	}
	delete(m, name)
	return true, f.save(m)
}
