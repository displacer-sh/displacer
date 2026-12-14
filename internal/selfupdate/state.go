package selfupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// stateFile is the agent's update bookkeeping in its state directory.
const stateFile = "update.json"

// stateFormat is update.json's format. A newer one is refused rather than
// overwritten.
const stateFormat = 1

// State is what an agent keeps across the restart an update takes.
type State struct {
	Format int `json:"format"`
	// Pending is an update installed but not yet confirmed healthy.
	Pending *Pending `json:"pending,omitempty"`
	// Bad is the versions that were rolled back here, never taken again.
	Bad []string `json:"bad,omitempty"`
}

// Pending is one update on trial: the binary at Exe is To, and Prev keeps
// From to roll back to.
type Pending struct {
	From     string    `json:"from"`
	To       string    `json:"to"`
	Exe      string    `json:"exe"`
	Prev     string    `json:"prev"`
	Attempts int       `json:"attempts"` // starts of To so far
	At       time.Time `json:"at"`
}

// loadState reads dir's update.json. A missing file is an empty State, and
// a newer format than this build knows is an error.
func loadState(dir string) (State, error) {
	b, err := os.ReadFile(filepath.Join(dir, stateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return State{Format: stateFormat}, nil
	}
	if err != nil {
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return State{}, fmt.Errorf("%s: %w", stateFile, err)
	}
	if s.Format > stateFormat {
		return State{}, fmt.Errorf("%s is format %d and this build reads up to %d", stateFile, s.Format, stateFormat)
	}
	s.Format = stateFormat
	return s, nil
}

// save writes the state atomically: a crash leaves the old file or the new.
// The deferred remove of the temporary file only finds it on failure.
func (s State) save(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, stateFile+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, stateFile))
}
