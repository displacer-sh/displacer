package device

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/trust"
)

// Files in the device's directory (<config>/team). Everything is 0600 in
// directories of 0700.
const (
	deviceKeyFile = "device.key"
	rootKeyFile   = "root.key"
	logFile       = "log.jsonl"
	teamFile      = "team.json"
	machinesFile  = "machines.json"
	joinFile      = "join.json"
	controlDir    = "control"
	controlKey    = "control.key"
	controlDB     = "control.db"
)

// TeamFile is team.json: which team this device is in, as whom, and how
// it reaches the team's control plane. Its presence means "in a team".
type TeamFile struct {
	// Team is the team's ID.
	Team string `json:"team"`
	// Person is the ID of this device's person in the team.
	Person string `json:"person"`
	// Device is this device's ID in the team.
	Device string `json:"device"`
	// Control is where the team's control plane is.
	Control ControlRef `json:"control"`
}

// ControlRef is where a team's control plane is: inside this daemon
// (Embedded), or a mesh node reached at Addr (host:port, or hub:NAME
// through the hub this machine joined) with a pinned certificate.
type ControlRef struct {
	// Embedded is set when the control plane runs inside this daemon. The
	// other fields are empty then.
	Embedded bool `json:"embedded,omitempty"`
	// Name is the control plane's node name on the mesh.
	Name string `json:"name,omitempty"`
	// Addr is where it's reached: host:port, or hub:NAME.
	Addr string `json:"addr,omitempty"`
	// Fingerprint pins the control plane's TLS certificate.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// String returns how the control plane is shown to people.
func (c ControlRef) String() string {
	if c.Embedded {
		return "this daemon"
	}
	return fmt.Sprintf("%s at %s", c.Name, c.Addr)
}

// readJSON reads path into v; a missing file reports false.
func readJSON(path string, v any) (bool, error) {
	return statefile.V1.Load(path, v)
}

// writeJSON writes v to path with mode 0600, through a temporary file so
// a reader never sees half of it.
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return statefile.V1.Save(path, v, 0o600)
}

// loadKeyIfExists loads the key at path; a missing file is the zero Key.
func loadKeyIfExists(path string) (trust.Key, error) {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return trust.Key{}, nil
	}
	return trust.LoadOrCreateKey(path)
}
