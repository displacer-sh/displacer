package wire

import (
	"fmt"
	"slices"
	"strings"
)

// Compatibility states, for a machine's note in `ps --all` and the app.
const (
	CompatOK           = "ok"           // same features as this build
	CompatOlder        = "older"        // lacks some of this build's features
	CompatNewer        = "newer"        // has features this build doesn't know
	CompatIncompatible = "incompatible" // outside the protocol window
)

// Compat is how a node's build fits with this one's.
type Compat struct {
	State string   `json:"state"`
	Lacks []string `json:"lacks,omitempty"` // this build's features it lacks
	Note  string   `json:"note"`
}

// Compare is how peer's build fits with local's (the nodes named localName
// and peerName). shown is what probing a legacy peer showed, and probed
// whether it was probed.
func Compare(localName string, local Version, peerName string, peer Version, shown []string, probed bool) Compat {
	if err := CheckWindow(localName, local, peerName, peer); err != nil {
		return Compat{State: CompatIncompatible, Note: err.Error()}
	}
	has := func(f string) bool { return peer.Has(f) || slices.Contains(shown, f) }
	var lacks []string
	for _, f := range local.Features {
		if !has(f) {
			lacks = append(lacks, f)
		}
	}
	if peer.Legacy() {
		c := Compat{State: CompatOlder, Note: fmt.Sprintf("a build from before versions, taken as protocol %d", LegacyProto)}
		if !probed {
			c.Note += "; what it can do is found by trying"
			return c
		}
		c.Lacks = lacks
		if len(lacks) > 0 {
			c.Note += "; it isn't shown to have " + strings.Join(lacks, ", ")
		}
		return c
	}
	if len(lacks) > 0 {
		return Compat{State: CompatOlder, Lacks: lacks,
			Note: fmt.Sprintf("%s lacks %s; update it for them", peer.Describe(), strings.Join(lacks, ", "))}
	}
	var extra []string
	for _, f := range peer.Features {
		if !local.Has(f) {
			extra = append(extra, f)
		}
	}
	if len(extra) > 0 || peer.Level() > local.Level() {
		note := fmt.Sprintf("%s is newer than this machine's %s", peer.Describe(), local.Describe())
		if len(extra) > 0 {
			note += "; update this machine to use " + strings.Join(extra, ", ")
		}
		return Compat{State: CompatNewer, Note: note}
	}
	return Compat{State: CompatOK, Note: "compatible: " + peer.Describe()}
}
