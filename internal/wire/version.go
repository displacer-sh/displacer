package wire

import (
	"fmt"
	"slices"

	"displacer.sh/displacer/internal/version"
)

// The protocol window. Proto is the level this build speaks and MinProto
// the oldest level it still answers. Proto goes up only for a real break.
// Adding a method or a field adds a Feature and leaves Proto alone, so every
// node at the same level works with every other however many releases
// apart they are.
const (
	Proto    = 1
	MinProto = 1
)

// LegacyProto is the level taken for a node that sends no version in its
// Hello: a build from before the handshake carried one. Those builds speak
// level 1, so they're accepted while MinProto is 1.
const LegacyProto = 1

// Version is what a node says about its build in the handshake: Hello and
// HelloReply carry it inline (build, proto, minProto, features). A node
// that sends none is legacy: Proto 0, read as LegacyProto, with no
// features listed.
type Version struct {
	Build    string   `json:"build,omitempty"`    // the release, like 1.4.2, or a commit for a dev build
	Proto    int      `json:"proto,omitempty"`    // the level it speaks
	MinProto int      `json:"minProto,omitempty"` // the oldest level it answers
	Features []string `json:"features,omitempty"` // names from the feature table
}

// This is this build's Version.
func This() Version {
	return Version{Build: version.Version, Proto: Proto, MinProto: MinProto, Features: FeatureNames()}
}

// Legacy reports whether the node sent no version.
func (v Version) Legacy() bool { return v.Proto == 0 }

// Level is the protocol level the node speaks.
func (v Version) Level() int {
	if v.Legacy() {
		return LegacyProto
	}
	return v.Proto
}

// Oldest is the oldest level the node answers.
func (v Version) Oldest() int {
	switch {
	case v.Legacy():
		return LegacyProto
	case v.MinProto <= 0 || v.MinProto > v.Proto:
		return v.Proto
	}
	return v.MinProto
}

// Has reports whether the node lists feature f. A legacy node lists none:
// callers either try and see or use what probing showed (LegacyShown).
func (v Version) Has(f string) bool { return slices.Contains(v.Features, f) }

// Describe names the build for messages: "displacer 1.4.2", or for a
// legacy node "a displacer build from before versions".
func (v Version) Describe() string {
	switch {
	case v.Legacy():
		return "a displacer build from before versions"
	case v.Build == "":
		return "an unnamed displacer build"
	}
	return "displacer " + v.Build
}

// UpgradeHow is how to update displacer on a node, for messages.
const UpgradeHow = "a server with deploy/update.sh HOST, a laptop with `make install` or the app's update"

// WindowError is a link refused because the two nodes share no protocol
// level.
type WindowError struct {
	// Local and Peer are the two nodes' names.
	Local, Peer string
	// LocalVer and PeerVer are their versions.
	LocalVer, PeerVer Version
	// Upgrade names the node that must be updated.
	Upgrade string
}

// Error names both nodes and their builds, and which one to update.
func (e *WindowError) Error() string {
	return fmt.Sprintf("%s runs %s (protocol %d) and %s runs %s (protocol %d): they share no protocol level; update displacer on %s (%s)",
		e.Peer, e.PeerVer.Describe(), e.PeerVer.Level(), e.Local, e.LocalVer.Describe(), e.LocalVer.Level(), e.Upgrade, UpgradeHow)
}

// CheckWindow decides whether a node running local can link with one
// running peer. They speak the lower of their two levels, which both must
// still answer. The error names the node to update: the one whose level
// is too old for the other. Both sides read the same message, so it names
// nodes rather than saying "this one" or "the other".
func CheckWindow(localName string, local Version, peerName string, peer Version) error {
	level := min(local.Level(), peer.Level())
	if level >= local.Oldest() && level >= peer.Oldest() {
		return nil
	}
	up := peerName
	if local.Level() < peer.Level() {
		up = localName
	}
	return &WindowError{Local: localName, Peer: peerName, LocalVer: local, PeerVer: peer, Upgrade: up}
}
