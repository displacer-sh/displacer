package release

import (
	"errors"
	"fmt"

	"aead.dev/minisign"
)

var (
	// ErrUnknownKey is a manifest signed by a key this build doesn't trust.
	ErrUnknownKey = errors.New("signed by a key this build doesn't trust")
	// ErrBadSignature is a signature that doesn't match the manifest.
	ErrBadSignature = errors.New("the signature doesn't match the manifest")
	// ErrNoKeys is a build with no release key to check anything against.
	ErrNoKeys = errors.New("this build trusts no release key (set DISPLACER_UPDATE_KEYS)")
)

// Verify checks the manifest's minisign signature against the trusted keys
// and only then reads it. The bytes are exactly what was signed: nothing is
// parsed before the signature checks out. The key ID in a signature is only
// a hint: it picks which keys to try, and the signature itself decides.
func Verify(manifest, signature []byte, keys []minisign.PublicKey) (Manifest, error) {
	if len(keys) == 0 {
		return Manifest{}, ErrNoKeys
	}
	var sig minisign.Signature
	if err := sig.UnmarshalText(signature); err != nil {
		return Manifest{}, fmt.Errorf("read the manifest's signature: %w", err)
	}
	var tried bool
	for _, k := range keys {
		if k.ID() != sig.KeyID {
			continue
		}
		tried = true
		if minisign.Verify(k, manifest, signature) {
			return parse(manifest)
		}
	}
	if !tried {
		return Manifest{}, fmt.Errorf("release manifest %w (key ID %s)", ErrUnknownKey, KeyID(sig.KeyID))
	}
	return Manifest{}, fmt.Errorf("release manifest: %w (key ID %s)", ErrBadSignature, KeyID(sig.KeyID))
}
