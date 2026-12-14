package provision

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"displacer.sh/displacer/internal/trust"
)

// version is the credential format's first field. A new format gets a new
// one, and an agent refuses one it can't read.
const version = "dxp1"

// codeBytes is the code's length before encoding: 256 random bits.
const codeBytes = 32

// Credential is what a new server joins with: its one-time join code,
// until when it works, and the team root key the log it takes must chain
// to. The laptop binds it to a machine name: it adds only the name it made
// the credential for.
type Credential struct {
	// Root is the team's root key ID, as [trust.PublicKey.ID] gives it.
	Root string
	// Expires is when the credential stops working. Neither side uses it
	// from then on.
	Expires time.Time
	// Code is the join code: 32 random bytes, base64url without padding.
	// It's a secret until the agent has joined.
	Code string
}

// New makes a credential for the team whose root key ID is root, with a
// fresh random code. Expires is kept in UTC to the second, as String
// writes it. crypto/rand.Read never fails, so New fails only on a bad
// root.
func New(root string, expires time.Time) (Credential, error) {
	if !trust.ValidID(root) {
		return Credential{}, fmt.Errorf("provision: root key ID %q is not valid", root)
	}
	b := make([]byte, codeBytes)
	_, _ = rand.Read(b)
	return Credential{Root: root, Expires: expires.UTC().Truncate(time.Second), Code: base64.RawURLEncoding.EncodeToString(b)}, nil
}

// String is the credential as DISPLACER_AGENT_PROVISION holds it:
// dxp1.ROOT.EXPIRES.CODE, with EXPIRES in Unix seconds. It needs no
// quoting in an env file.
func (c Credential) String() string {
	return strings.Join([]string{version, c.Root, strconv.FormatInt(c.Expires.Unix(), 10), c.Code}, ".")
}

// Parse reads a credential [Credential.String] wrote, ignoring space
// around it. It checks the format, the root key ID, the expiry's form and
// the code's length. It doesn't check whether the credential has expired:
// call [Credential.Expired] for that. Its errors never
// quote the input, which holds the code.
func Parse(s string) (Credential, error) {
	parts := strings.Split(strings.TrimSpace(s), ".")
	if len(parts) != 4 || parts[0] != version {
		return Credential{}, errors.New("not a displacer join credential (dxp1.ROOT.EXPIRES.CODE)")
	}
	unix, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || unix <= 0 {
		return Credential{}, errors.New("the join credential's expiry is not valid")
	}
	if !trust.ValidID(parts[1]) {
		return Credential{}, errors.New("the join credential's root key ID is not valid")
	}
	if b, err := base64.RawURLEncoding.DecodeString(parts[3]); err != nil || len(b) != codeBytes {
		return Credential{}, errors.New("the join credential's code is not valid")
	}
	return Credential{Root: parts[1], Expires: time.Unix(unix, 0).UTC(), Code: parts[3]}, nil
}

// Expired reports whether the credential no longer works at now.
func (c Credential) Expired(now time.Time) bool { return !now.Before(c.Expires) }
