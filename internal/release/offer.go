package release

import (
	"strings"

	"golang.org/x/mod/semver"

	"displacer.sh/displacer/internal/version"
)

// How much newer a channel's release is than the app that asks. A major or
// minor release is suggested: the app shows it with its notes. A patch is
// only marked where the app's version is shown.
const (
	OfferNone  = ""
	OfferPatch = "patch"
	OfferMinor = "minor"
	OfferMajor = "major"
)

// Offer is what a channel's newest release means to an app at some version.
type Offer struct {
	Kind    string  `json:"kind"`              // OfferNone, OfferPatch, OfferMinor or OfferMajor
	Current string  `json:"current"`           // the app's version
	Version string  `json:"version,omitempty"` // the channel's newest, when it's newer
	Notes   []Notes `json:"notes,omitempty"`   // the minors it would get, newest first
}

// Suggest weighs a verified manifest against an app's version. A build
// that isn't a release (0.4.1-dev.3+gabc1234) is never offered anything:
// it's someone working on displacer, who updates from source.
func Suggest(current string, m Manifest) Offer {
	o := Offer{Current: current}
	if !version.IsRelease(current) || !version.IsRelease(m.Version) || version.Compare(m.Version, current) <= 0 {
		return o
	}
	o.Version = m.Version
	cur, next := "v"+current, "v"+m.Version
	switch {
	case semver.Major(next) != semver.Major(cur):
		o.Kind = OfferMajor
	case semver.MajorMinor(next) != semver.MajorMinor(cur):
		o.Kind = OfferMinor
	default:
		o.Kind = OfferPatch
		return o
	}
	have := strings.TrimPrefix(semver.MajorMinor(cur), "v")
	for _, n := range m.Notes {
		if version.Compare(n.Version+".0", have+".0") > 0 && version.Compare(n.Version+".0", m.Version) <= 0 {
			o.Notes = append(o.Notes, n)
		}
	}
	return o
}
