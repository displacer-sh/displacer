package kube

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"displacer.sh/displacer/internal/statefile"
)

// replacedBuild is a team build a newer push replaced.
type replacedBuild struct {
	Prefix string    `json:"prefix"` // the push login's REGISTRY
	Repo   string    `json:"repo"`   // full name, without tag or digest
	Digest string    `json:"digest"`
	At     time.Time `json:"at"`
}

// keptRepo is a team repository this cluster put keep tags in.
type keptRepo struct {
	Prefix string `json:"prefix"`
	Repo   string `json:"repo"`
}

// pushedBuild is a team repository this agent pushed a build to. A
// registry can't be asked for them (GHCR has no catalog), so a gone
// instance's builds are found here (ForgetBuilds).
type pushedBuild struct {
	Prefix string `json:"prefix"`
	Repo   string `json:"repo"` // full name
	Tag    string `json:"tag"`  // as ImageBuild got it: owner/displacer-…:dev
}

// replacedBook is this agent's record of team builds, on disk: the
// repositories it pushed to, and the builds a newer push replaced.
type replacedBook struct {
	path   string
	mu     sync.Mutex
	loaded bool
	builds []replacedBuild
	pushed []pushedBuild
	kept   []keptRepo
	warned map[string]bool // hosts that refuse deletes, said once
}

// bookFile is the record as stored.
type bookFile struct {
	Replaced []replacedBuild `json:"replaced"`
	Pushed   []pushedBuild   `json:"pushed"`
	Kept     []keptRepo      `json:"kept,omitempty"`
}

// bookFormat is the file's format. The first form, a bare list of replaced
// builds, is read by load as before and rewritten in this one.
var bookFormat = statefile.V1

// load reads the record from disk once. A missing or unreadable file is
// an empty record. b.mu must be held.
func (b *replacedBook) load() {
	if b.loaded {
		return
	}
	b.loaded = true
	if b.path == "" {
		return
	}
	raw, err := os.ReadFile(b.path)
	if err != nil {
		return
	}
	var f bookFile
	if bookFormat.Decode(b.path, raw, &f) == nil {
		b.builds, b.pushed, b.kept = f.Replaced, f.Pushed, f.Kept
		return
	}
	_ = json.Unmarshal(raw, &b.builds)
}

// save writes the record to disk, if it has a path. b.mu must be held.
func (b *replacedBook) save() error {
	if b.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(b.path), 0o700); err != nil {
		return err
	}
	return bookFormat.Save(b.path, bookFile{Replaced: b.builds, Pushed: b.pushed, Kept: b.kept}, 0o600)
}

// addKept books a team repository this cluster put keep tags in, once.
func (b *replacedBook) addKept(k keptRepo) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.load()
	for _, q := range b.kept {
		if q == k {
			return nil
		}
	}
	b.kept = append(b.kept, k)
	return b.save()
}

// addPushed books a team repository pushed to, once.
func (b *replacedBook) addPushed(p pushedBuild) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.load()
	for _, q := range b.pushed {
		if q == p {
			return nil
		}
	}
	b.pushed = append(b.pushed, p)
	return b.save()
}

// add books a replaced build.
func (b *replacedBook) add(r replacedBuild) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.load()
	b.builds = append(b.builds, r)
	return b.save()
}
