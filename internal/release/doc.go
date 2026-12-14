// Package release describes a displacer release as a channel publishes it:
// a manifest naming the version, its protocol levels and a binary per
// platform with its sha256, signed with minisign by a key kept offline.
//
// `make release` writes the manifest with [Build] (through cmd/release) and
// signs it with the minisign command. Agents fetch it through
// internal/selfupdate, which trusts a manifest only after [Verify] and then
// asks [Decide] or [Choose] whether to install it. [TrustedKeys] is the set
// of public keys a manifest may be signed by. Nothing here holds a private
// key.
package release
