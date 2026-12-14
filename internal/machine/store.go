package machine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/trust"
)

const (
	teamFileName = "team.json"
	envelopeDir  = "envelopes"
)

// ControlInfo is how a machine reaches the control plane it enrolled
// through. It's kept in team.json.
type ControlInfo struct {
	// Name is the control plane's node name.
	Name string `json:"name"`
	// Fingerprint is its TLS certificate's fingerprint, pinned at joining.
	Fingerprint string `json:"fingerprint"`
	// Addr is its host:port, when the machine connects to it directly.
	Addr string `json:"addr,omitempty"`
	// Hub is set when the machine reaches it through the hub it joined.
	Hub bool `json:"hub,omitempty"`
}

// pending is an enrollment request waiting at a control plane: the code
// is redeemed, so a restart waits on the same request.
type pending struct {
	Team    string      `json:"team"`
	ID      int64       `json:"id"`
	Control ControlInfo `json:"control"`
}

// teamFile is team.json: what the log can't say.
type teamFile struct {
	Team    string       `json:"team,omitempty"`
	Control *ControlInfo `json:"control,omitempty"`
	// Acted is the last record whose effects (purge, disconnect) are done.
	Acted uint64 `json:"acted"`
	// Purge is the owners of removed people whose purge is still to do.
	Purge   []string `json:"purge,omitempty"`
	Pending *pending `json:"pending,omitempty"`
}

// loadTeamFile reads dir's team.json. A missing file is an empty one.
func loadTeamFile(dir string) (teamFile, error) {
	var tf teamFile
	if _, err := statefile.V1.Load(filepath.Join(dir, teamFileName), &tf); err != nil {
		return tf, fmt.Errorf("machine: %w", err)
	}
	return tf, nil
}

// saveTeamFile writes dir's team.json, readable only by its owner.
func saveTeamFile(dir string, tf teamFile) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("machine: %w", err)
	}
	if err := statefile.V1.Save(filepath.Join(dir, teamFileName), tf, 0o600); err != nil {
		return fmt.Errorf("machine: %w", err)
	}
	return nil
}

// writeFile replaces path with data, mode 0600, through a temporary file
// so a reader never sees half of it.
func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("machine: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("machine: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("machine: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("machine: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("machine: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("machine: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("machine: %w", err)
	}
	return nil
}

// saveLocked writes m.tf. m.mu is held.
func (m *Machine) saveLocked() error { return saveTeamFile(m.o.Dir, m.tf) }

// envelopePath is where env's envelope is stored. Callers check that env
// is a valid environment name, which keeps the path inside the envelope
// directory.
func (m *Machine) envelopePath(env string) string {
	return filepath.Join(m.o.Dir, envelopeDir, env+".json")
}

// storeEnvelope keeps e as its environment's latest envelope.
func (m *Machine) storeEnvelope(e sealed.Envelope) error {
	if !trust.ValidEnvName(e.Env) {
		return fmt.Errorf("machine: environment name %q is not valid", e.Env)
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return writeFile(m.envelopePath(e.Env), b)
}

// loadEnvelope reads env's stored envelope; fs.ErrNotExist if none.
func (m *Machine) loadEnvelope(env string) (sealed.Envelope, error) {
	var e sealed.Envelope
	if !trust.ValidEnvName(env) {
		return e, fmt.Errorf("machine: environment name %q is not valid", env)
	}
	b, err := os.ReadFile(m.envelopePath(env))
	if err != nil {
		return e, err
	}
	if err := json.Unmarshal(b, &e); err != nil {
		return e, fmt.Errorf("machine: stored envelope of %s: %w", env, err)
	}
	return e, nil
}

// storedEnvs lists the environments with a stored envelope.
func (m *Machine) storedEnvs() []string {
	des, err := os.ReadDir(filepath.Join(m.o.Dir, envelopeDir))
	if err != nil {
		return nil
	}
	var out []string
	for _, de := range des {
		if env, ok := strings.CutSuffix(de.Name(), ".json"); ok && trust.ValidEnvName(env) {
			out = append(out, env)
		}
	}
	return out
}
