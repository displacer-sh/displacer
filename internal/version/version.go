// Package version carries what the build stamped into the binary, and the
// semver rules every node compares builds by.
//
// The three values are set through -ldflags by the Makefile (`make build`,
// `make release`). scripts/version.sh derives Version from git: a tag
// vX.Y.Z gives the release X.Y.Z, and anything else is a pre-release such as
// 0.1.1-dev.4+gabc1234. A plain `go build` or `go run` reads 0.0.0-dev,
// "none" and "".
package version

import (
	"strings"

	"golang.org/x/mod/semver"
)

// The build stamp. These are variables only so that -ldflags -X can set
// them; nothing assigns them at run time.
var (
	// Version is the build's semver version, without a leading "v".
	Version = "0.0.0-dev"
	// Commit is the git commit the build came from.
	Commit = "none"
	// BuildDate is when the build was made, or "" when it wasn't stamped.
	BuildDate = ""
)

// String is the one-line form `displacer version` prints and the daemon and
// agent log at startup.
func String() string {
	s := Version + " (" + Commit
	if BuildDate != "" {
		s += ", " + BuildDate
	}
	return s + ")"
}

// canonical is v in the form golang.org/x/mod/semver reads: with a leading
// "v". It's "" when v isn't semver.
func canonical(v string) string {
	if !strings.HasPrefix(v, "v") {
		v = "v" + v
	}
	if !semver.IsValid(v) {
		return ""
	}
	return v
}

// Valid reports whether v is a full semver version (1.4.2, 1.5.0-rc.1,
// 0.1.1-dev.4+gabc1234), with or without a leading "v".
func Valid(v string) bool {
	c := canonical(v)
	// semver.IsValid takes v1 and v1.4 as shorthands: a build needs all three.
	return c != "" && semver.Canonical(c)+semver.Build(c) == c
}

// Parse is v without its leading "v", or ok false when v isn't a full
// semver version.
func Parse(v string) (string, bool) {
	if !Valid(v) {
		return "", false
	}
	return strings.TrimPrefix(v, "v"), true
}

// Compare is -1, 0 or +1 as a is older than, the same as or newer than b, by
// semver precedence: a pre-release is older than its release, and build
// metadata (+gabc1234) doesn't count. A version that isn't semver is older
// than any that is, and two of them are equal.
func Compare(a, b string) int {
	ca, cb := "", ""
	if Valid(a) {
		ca = canonical(a)
	}
	if Valid(b) {
		cb = canonical(b)
	}
	return semver.Compare(ca, cb)
}

// IsRelease reports whether v is a release: X.Y.Z with no pre-release and
// no build metadata, as a tag vX.Y.Z builds.
func IsRelease(v string) bool {
	c := canonical(v)
	return Valid(v) && semver.Prerelease(c) == "" && semver.Build(c) == ""
}
