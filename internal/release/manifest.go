package release

import (
	"bytes"
	"encoding/json"
	"fmt"
	"runtime"
	"time"

	"displacer.sh/displacer/internal/version"
	"displacer.sh/displacer/internal/wire"
)

// Format is the manifest format this build reads. A manifest with a higher
// format changed in a way an older agent mustn't guess at, so it's refused.
const Format = 1

// Proto is the protocol level this build speaks and MinProto the oldest it
// still answers. They're the tunnel handshake's levels, so a release's
// levels say which peers it can still talk to.
const (
	Proto    = wire.Proto
	MinProto = wire.MinProto
)

// Manifest is a channel's newest release. Its fields are only ever added
// to; a change an older agent must not ignore raises Format.
type Manifest struct {
	Format  int    `json:"format"`
	Version string `json:"version"` // semver, without the leading v
	// Proto is the protocol level the release speaks and MinProto the
	// oldest it still answers. An agent takes the release only if its own
	// level is in that range, so it can still talk to the laptops it
	// talks to now.
	Proto    int       `json:"proto"`
	MinProto int       `json:"minProto,omitempty"` // 0: the same as Proto
	Issued   time.Time `json:"issued"`
	// Artifacts are the binaries by platform (linux-amd64).
	Artifacts map[string]Artifact `json:"artifacts"`
	// Notes are every minor release's notes up to this one, newest first,
	// for the app's What's new.
	Notes []Notes `json:"notes,omitempty"`
	// Appcast is the Mac app's Sparkle feed, relative to the manifest's URL
	// or absolute. The app installs from it when a person asks.
	Appcast string `json:"appcast,omitempty"`
}

// Artifact is one platform's binary: where it is, relative to the
// manifest's URL or absolute, and its sha256 in hex.
type Artifact struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Platform is this binary's platform as a manifest names it: GOOS-GOARCH.
func Platform() string { return runtime.GOOS + "-" + runtime.GOARCH }

// Window is the protocol levels a release answers: MinProto to Proto.
func (m Manifest) Window() (lo, hi int) {
	if m.MinProto == 0 {
		return m.Proto, m.Proto
	}
	return m.MinProto, m.Proto
}

// Marshal returns the manifest as it's signed and published: indented JSON
// ending in a newline.
func (m Manifest) Marshal() ([]byte, error) {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// parse reads a manifest whose signature already checked out and refuses
// one this build can't read whole. Unknown fields are allowed because
// fields are only ever added, and a change that can't be ignored raises
// Format.
func parse(b []byte) (Manifest, error) {
	var m Manifest
	if err := json.NewDecoder(bytes.NewReader(b)).Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("read the release manifest: %w", err)
	}
	switch {
	case m.Format < 1:
		return Manifest{}, fmt.Errorf("the release manifest has no format")
	case m.Format > Format:
		return Manifest{}, fmt.Errorf("the release manifest is format %d and this build reads up to %d: update displacer by hand", m.Format, Format)
	case !version.Valid(m.Version):
		return Manifest{}, fmt.Errorf("the release manifest's version %q isn't semver", m.Version)
	case m.Proto < 1:
		return Manifest{}, fmt.Errorf("the release manifest names no protocol level")
	case m.MinProto > m.Proto:
		return Manifest{}, fmt.Errorf("the release manifest's minProto %d is above its proto %d", m.MinProto, m.Proto)
	}
	return m, nil
}
