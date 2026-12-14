package wire

// MUpdate asks an agent to check its release channel now and install
// what it offers (feature updateNow). The agent uses its own channel and
// release keys: the caller never names a binary or a URL.
const MUpdate = "update" // UpdateParams -> UpdateResult

// UpdateParams is what a person asks of an agent's update.
type UpdateParams struct {
	// Version is the release to expect, "" for whatever the channel
	// offers. The channel offers one release, so this only guards
	// against installing something other than what was asked.
	Version string `json:"version,omitempty"`
	// AllowDowngrade takes a release older than the agent's own.
	AllowDowngrade bool `json:"allowDowngrade,omitempty"`
	// Check says what would happen and installs nothing.
	Check bool `json:"check,omitempty"`
}

// What came of an update asked for (UpdateResult.Outcome).
const (
	UpdateCurrent    = "current"    // the agent runs what the channel offers
	UpdateAvailable  = "available"  // Check: it would install Offered
	UpdateInstalling = "installing" // installed; the agent restarts into it after replying
	UpdateRefused    = "refused"    // a verified release it won't take: Reason says why
)

// UpdateResult is what an agent did about an update asked for. A failure
// to reach the channel, verify it or install comes back as an error.
type UpdateResult struct {
	Outcome string `json:"outcome"`
	From    string `json:"from"`              // the build the agent runs
	Offered string `json:"offered,omitempty"` // the channel's release
	Reason  string `json:"reason,omitempty"`  // why it was refused
}
