package trust

import (
	"fmt"
	"strings"

	"golang.org/x/mod/semver"
)

// KindMinBuild sets the oldest displacer build the team accepts. Control
// planes refuse certificates to devices below it, and a machine below it
// refuses team sessions until it is updated.
const KindMinBuild = "team.minbuild"

// MinBuildBody names the team's minimum build, a semver release like
// "1.4.2" or "1.5.0-rc.1". Empty clears it.
type MinBuildBody struct {
	Build string `json:"build"`
}

// Validate checks the build is empty or a release number, as
// [ValidRelease] says.
func (b MinBuildBody) Validate() error {
	if b.Build != "" && !ValidRelease(b.Build) {
		return fmt.Errorf("minimum build %q is not a release like 1.4.2", b.Build)
	}
	return nil
}

// applyMinBuild sets or clears the team's minimum build, signed by an
// admin or the root key.
func applyMinBuild(s *State, r Record, g signer) (func(), error) {
	b, err := decode[MinBuildBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an owner or admin")
	}
	return func() { s.minBuild = b.Build }, nil
}

// MinBuild is the oldest build the team accepts; "" when it sets none.
func (s *State) MinBuild() string { return s.minBuild }

// ValidRelease reports whether v is a full semver release number without
// a leading "v" or build metadata: 1.4.2, or 1.5.0-rc.1.
func ValidRelease(v string) bool {
	return !strings.HasPrefix(v, "v") && semver.Canonical("v"+v) == "v"+v
}

// BuildAtLeast reports whether a node running build meets the team's
// minimum build. Every build meets an empty minimum. Otherwise build must be
// semver (with or without a leading "v"; git describe's "v1.4.2-3-gabc"
// counts as a pre-release of 1.4.2) and not older than min. A build that
// isn't semver, like "dev", a commit hash or "", can't be shown to meet
// a minimum, so it never does: a team that sets one accepts only
// numbered releases.
func BuildAtLeast(build, minimum string) bool {
	if minimum == "" {
		return true
	}
	b := "v" + strings.TrimPrefix(build, "v")
	if !fullSemver(b) || !fullSemver("v"+minimum) {
		return false
	}
	return semver.Compare(b, "v"+minimum) >= 0
}

// fullSemver reports whether v is semver with all three numbers, so a
// commit hash of digits only ("v1234567") isn't taken for a release.
func fullSemver(v string) bool {
	core, _, _ := strings.Cut(v, "+")
	core, _, _ = strings.Cut(core, "-")
	return semver.IsValid(v) && strings.Count(core, ".") == 2
}

// BuildBelowError is the refusal for a node whose build is below the
// team's minimum. who names the node for people, such as "this device".
func BuildBelowError(who, build, minimum string) error {
	if build == "" {
		build = "an unnamed build"
	}
	return fmt.Errorf("%s runs displacer %s, and this team needs %s or newer: update displacer", who, build, minimum)
}
