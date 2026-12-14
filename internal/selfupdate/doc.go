// Package selfupdate lets an agent update itself from a release channel.
//
// An [Updater] fetches the channel's manifest and its minisign signature
// and verifies them against the trusted release keys (internal/release).
// It refuses anything older, anything already rolled back here and
// anything outside this build's protocol levels. Then it downloads the
// platform's binary, checks its sha256, runs it once ([Preflight]) and
// swaps it in place of the running binary with one rename. The agent then
// exits so its supervisor (systemd) starts the new binary.
//
// On the next start [Startup] puts the new binary on trial. It confirms
// itself once it has run [ConfirmAfter], or rolls back to the old binary
// after [MaxAttempts] starts that didn't stay up. [Updater.Run] is the
// agent's timer and [Updater.Now] is a check a person asks for. The
// bookkeeping lives in update.json in the agent's state directory.
package selfupdate
