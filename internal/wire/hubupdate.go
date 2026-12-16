package wire

// A hub updates itself from its own release channel as an agent does, and
// a member that joined with the hub's shared token can ask it to now
// (feature hubUpdate). As with MUpdate, the caller never names a binary
// or a URL.
const (
	// MHubUpdate: member -> hub, UpdateParams -> UpdateResult. The hub
	// checks its channel now and, unless Check, installs what it offers
	// and restarts after replying.
	MHubUpdate = "hubUpdate"
	// MHubRelease: member -> hub, no params -> *ReleaseStatus. What the
	// hub's channel offered at its last check: null before the first, or
	// with no channel.
	MHubRelease = "hubRelease"
)
