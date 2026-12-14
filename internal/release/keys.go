package release

import (
	"errors"
	"fmt"
	"strings"

	"aead.dev/minisign"
)

// builtinKeys is the release public keys this build trusts, set by
// -ldflags "-X displacer.sh/displacer/internal/release.builtinKeys=..."
// from deploy/release/*.pub (`make build`, `make release`): minisign public
// keys in base64, separated by commas. Empty in a plain `go build`, which
// then trusts only the keys DISPLACER_UPDATE_KEYS adds.
var builtinKeys = ""

// ParseKey reads one minisign public key: the base64 line of a .pub file.
func ParseKey(s string) (minisign.PublicKey, error) {
	var k minisign.PublicKey
	if err := k.UnmarshalText([]byte(strings.TrimSpace(s))); err != nil {
		return minisign.PublicKey{}, fmt.Errorf("release key %q: %w", s, err)
	}
	return k, nil
}

// ParseKeys reads public keys separated by commas, skipping empty ones.
func ParseKeys(list string) ([]minisign.PublicKey, error) {
	var keys []minisign.PublicKey
	var errs []error
	for s := range strings.SplitSeq(list, ",") {
		if strings.TrimSpace(s) == "" {
			continue
		}
		k, err := ParseKey(s)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		keys = append(keys, k)
	}
	return keys, errors.Join(errs...)
}

// TrustedKeys returns the keys a manifest may be signed by: the ones built in,
// then extra (DISPLACER_UPDATE_KEYS). A key built in that doesn't parse is
// an error, not a key quietly dropped.
func TrustedKeys(extra []string) ([]minisign.PublicKey, error) {
	keys, err := ParseKeys(builtinKeys)
	if err != nil {
		return nil, fmt.Errorf("built-in %w", err)
	}
	more, err := ParseKeys(strings.Join(extra, ","))
	if err != nil {
		return nil, err
	}
	return append(keys, more...), nil
}

// KeyID formats a key ID as minisign prints it: 16 hex digits, uppercase.
func KeyID(id uint64) string { return fmt.Sprintf("%016X", id) }
