// Package pairing keeps this machine's links outside its team: the hub
// (relay) it joined, with the hub's token and pinned certificate, and the
// node name it presented when it joined. It is state, like
// ~/.ssh/known_hosts, not configuration: `displacer hub join` writes it, and
// nobody edits it by hand. Team machines are the team's (internal/device).
package pairing

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"displacer.sh/displacer/internal/statefile"
)

// Store reads and writes the joined hub and node name in a directory (the
// config directory).
type Store struct {
	dir string
}

// NewStore returns a Store kept in dir, usually the config directory.
func NewStore(dir string) Store { return Store{dir: dir} }

// nodePath is the plain-text file holding the saved node name.
func (s Store) nodePath() string { return filepath.Join(s.dir, "node") }

// NodeName is the node name this machine joined a hub with, or "" if none
// was saved.
func (s Store) NodeName() string {
	b, err := os.ReadFile(s.nodePath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SaveNodeName records the node name this machine joined with, so the
// daemon presents the same name later.
func (s Store) SaveNodeName(name string) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("save node name: %w", err)
	}
	if err := os.WriteFile(s.nodePath(), []byte(name+"\n"), 0o600); err != nil {
		return fmt.Errorf("save node name: %w", err)
	}
	return nil
}

// Hub is the hub this machine joined: where it is, its token, and its
// certificate (pinned on first use) and name.
type Hub struct {
	// Name is the hub's node name.
	Name string `json:"name"`
	// Addr is the hub's host:port.
	Addr string `json:"addr"`
	// Token is the secret the hub admits nodes with.
	Token string `json:"token"`
	// Fingerprint is the hub's certificate fingerprint, pinned when this
	// machine joined.
	Fingerprint string `json:"fingerprint"`
}

// hubPath is the versioned JSON file holding the joined hub.
func (s Store) hubPath() string { return filepath.Join(s.dir, "hub.json") }

// Hub returns the joined hub, if any.
func (s Store) Hub() (Hub, bool, error) {
	var h Hub
	found, err := statefile.V1.Load(s.hubPath(), &h)
	if err != nil || !found {
		return Hub{}, false, err
	}
	return h, true, nil
}

// SaveHub records the joined hub.
func (s Store) SaveHub(h Hub) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("save hub: %w", err)
	}
	if err := statefile.V1.Save(s.hubPath(), h, 0o600); err != nil {
		return fmt.Errorf("save hub: %w", err)
	}
	return nil
}

// ViaHub is the address prefix of a node reached through the hub, as in
// "hub:pg".
const ViaHub = "hub:"
