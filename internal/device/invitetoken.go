package device

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/pairing"
)

// InvitePrefix starts every invite token, so a token can be told from a
// bare TEAM:CODE, and found in a pasted command line.
const InvitePrefix = "dxi1."

// InviteToken is everything a device needs to join a team, as one string
// a person can paste: the one-time code, the control plane and its
// certificate, and the team's hub with a one-time pass onto it. Joining
// with it is one step (`displacer join TOKEN`, or pasting it in the app).
// Whoever holds it can ask to join, as whoever holds the code could; an
// admin still checks six words before anything is let in.
type InviteToken struct {
	// Code is TEAM:CODE.
	Code string `json:"c"`
	// Control is the control plane's address, host:port or hub:NAME, and
	// ControlFP its certificate's fingerprint.
	Control   string `json:"a"`
	ControlFP string `json:"f,omitempty"`
	// Hub is the team's hub, if the inviter is on one.
	Hub *HubPass `json:"h,omitempty"`
}

// HubPass is a hub's address and certificate, and a one-time token that
// lets one new node onto it.
type HubPass struct {
	Addr        string `json:"a"`
	Fingerprint string `json:"f"`
	Token       string `json:"t"`
}

// String is the token: InvitePrefix and the JSON in URL-safe base64.
func (t InviteToken) String() string {
	raw, _ := json.Marshal(t) // only strings: Marshal can't fail
	return InvitePrefix + base64.RawURLEncoding.EncodeToString(raw)
}

// errNotInvite is ParseInviteToken on something with no token in it.
var errNotInvite = errors.New("that isn't an invite (it starts with " + InvitePrefix + ")")

// IsInviteToken reports whether s holds an invite token, alone or in a
// pasted command line.
func IsInviteToken(s string) bool { return strings.Contains(s, InvitePrefix) }

// ParseInvite reads what a person pasted to join: an invite token, or
// the older command a build before tokens printed, `displacer join
// TEAM:CODE --control ADDR [--control-fp FP]`, or its arguments. The
// older form has no hub pass: a control plane through the hub needs this
// laptop on the hub already.
func ParseInvite(s string) (InviteToken, error) {
	if IsInviteToken(s) {
		return ParseInviteToken(s)
	}
	var t InviteToken
	fields := strings.Fields(s)
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		name, val, eq := strings.Cut(f, "=")
		switch name {
		case "--control", "--control-fp":
			if !eq {
				if i+1 >= len(fields) {
					return t, fmt.Errorf("%s needs a value", name)
				}
				i++
				val = fields[i]
			}
			if name == "--control" {
				t.Control = val
			} else {
				t.ControlFP = val
			}
		default:
			if _, _, err := SplitCode(f); err == nil {
				t.Code = f
			}
		}
	}
	if t.Code == "" {
		return t, errNotInvite
	}
	if t.Control == "" {
		return t, errors.New("that code needs its control plane: paste the whole command the invite printed")
	}
	if t.ViaHub() && t.ControlFP == "" {
		return t, errors.New("a control plane reached through the hub needs --control-fp, which the invite printed")
	}
	return t, nil
}

// ParseInviteToken reads an invite token. s may be the token alone or a
// whole pasted command line such as `displacer join dxi1.…`.
func ParseInviteToken(s string) (InviteToken, error) {
	var t InviteToken
	field := ""
	for f := range strings.FieldsSeq(s) {
		if strings.HasPrefix(f, InvitePrefix) {
			field = f
			break
		}
	}
	if field == "" {
		return t, errNotInvite
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(field, InvitePrefix))
	if err != nil {
		return t, fmt.Errorf("the invite is cut short or changed: %w", err)
	}
	if err := json.Unmarshal(raw, &t); err != nil {
		return t, fmt.Errorf("the invite is cut short or changed: %w", err)
	}
	return t, t.Check()
}

// ViaHub reports whether the control plane is reached through the hub.
func (t InviteToken) ViaHub() bool { return strings.HasPrefix(t.Control, pairing.ViaHub) }

// Check says what's missing from a token.
func (t InviteToken) Check() error {
	if _, _, err := SplitCode(t.Code); err != nil {
		return fmt.Errorf("the invite's code: %w", err)
	}
	if t.Control == "" {
		return errors.New("the invite names no control plane")
	}
	if t.ViaHub() && (t.ControlFP == "" || t.Hub == nil) {
		return errors.New("the invite's control plane is reached through a hub, and the invite doesn't carry the hub or the control plane's certificate")
	}
	if h := t.Hub; h != nil && (h.Addr == "" || h.Fingerprint == "" || h.Token == "") {
		return errors.New("the invite's hub pass is incomplete")
	}
	return nil
}
