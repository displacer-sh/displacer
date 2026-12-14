package release

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/version"
)

// Why a verified manifest isn't taken. ErrUpToDate is the ordinary case.
// The rest are refusals, each logged with its reason.
var (
	// ErrUpToDate is a release that's the version this build already is.
	ErrUpToDate = errors.New("up to date")
	// ErrDowngrade is a release older than this build, when the Ask doesn't
	// allow going back.
	ErrDowngrade = errors.New("older than this build")
	// ErrProto is a release whose protocol levels don't include this
	// build's, so it couldn't talk to the peers this build talks to.
	ErrProto = errors.New("outside the protocol levels this build talks to")
	// ErrRolledBack is a release that failed to start on this machine
	// before and was rolled back.
	ErrRolledBack = errors.New("failed to start here before")
	// ErrNoPlatform is a release with no binary for this platform.
	ErrNoPlatform = errors.New("no binary for this platform")
	// ErrNotOffered is a release asked for by version that the channel
	// doesn't offer: it offers one release, its newest.
	ErrNotOffered = errors.New("not what the channel offers")
	// ErrBelowMinBuild is a release older than the team's minimum build.
	ErrBelowMinBuild = errors.New("below the team's minimum build")
)

// Ask is what a person asked for when they update an agent by hand: a
// version to expect, whether to go back to an older one, and the team's
// minimum build, which nothing installs below. The zero Ask is what an
// agent's own timer asks for.
type Ask struct {
	Version        string // "" for whatever the channel offers
	AllowDowngrade bool
	MinBuild       string // "" for none
}

// Here is what a manifest is weighed against: this build, where it runs,
// and the versions that were rolled back on this machine.
type Here struct {
	Version  string   // this build's (version.Version)
	Proto    int      // the level this build speaks (Proto)
	Platform string   // GOOS-GOARCH (Platform)
	Bad      []string // versions rolled back here, never taken again
}

// Decide returns the artifact to install from a verified manifest, or why
// not. It never takes an older version, one already rolled back here, or
// one that couldn't talk to what this build talks to.
func Decide(m Manifest, h Here) (Artifact, error) { return Choose(m, h, Ask{}) }

// Choose is [Decide] for what a person asked: the channel's release only if
// it's the version they named, an older one only when they allow it, and
// never one below the team's minimum build.
func Choose(m Manifest, h Here, ask Ask) (Artifact, error) {
	if ask.Version != "" && version.Compare(m.Version, ask.Version) != 0 {
		return Artifact{}, fmt.Errorf("%s is %w: it offers %s", ask.Version, ErrNotOffered, m.Version)
	}
	switch c := version.Compare(m.Version, h.Version); {
	case c == 0:
		return Artifact{}, fmt.Errorf("%s is %w", h.Version, ErrUpToDate)
	case c < 0 && !ask.AllowDowngrade:
		return Artifact{}, fmt.Errorf("the channel offers %s, %w (%s); downgrades are refused", m.Version, ErrDowngrade, h.Version)
	}
	if !trust.BuildAtLeast(m.Version, ask.MinBuild) {
		return Artifact{}, fmt.Errorf("%s is %w (%s)", m.Version, ErrBelowMinBuild, ask.MinBuild)
	}
	if slices.ContainsFunc(h.Bad, func(v string) bool { return version.Compare(v, m.Version) == 0 }) {
		return Artifact{}, fmt.Errorf("%s %w and was rolled back", m.Version, ErrRolledBack)
	}
	if lo, hi := m.Window(); h.Proto < lo || h.Proto > hi {
		return Artifact{}, fmt.Errorf("%s speaks protocol levels %d to %d, %w (level %d): update it by hand with its peers",
			m.Version, lo, hi, ErrProto, h.Proto)
	}
	a, ok := m.Artifacts[h.Platform]
	if !ok || a.URL == "" {
		return Artifact{}, fmt.Errorf("%s has %w (%s)", m.Version, ErrNoPlatform, h.Platform)
	}
	if b, err := hex.DecodeString(a.SHA256); err != nil || len(b) != 32 {
		return Artifact{}, fmt.Errorf("%s's %s binary has no valid sha256", m.Version, h.Platform)
	}
	return a, nil
}
