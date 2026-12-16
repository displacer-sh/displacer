package wire

import (
	"time"

	"displacer.sh/displacer/internal/trust"
)

// MCtlBrowserKeys: admins, CtlTeamParams -> []CtlBrowserKey. A control
// plane that serves a web app lists the browser keys its people made and
// that no admin.add names yet, for the owner's device to add with the
// root key. Other control planes answer it as an unknown method.
const MCtlBrowserKeys = "ctl.browserkeys"

// CtlBrowserKey is a key a person's browser made to sign the team's
// records, waiting for admin.add. Person is the team person the web
// account that made it is, "" if it is none; Identity is theirs.
type CtlBrowserKey struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Person   string          `json:"person,omitempty"`
	Identity string          `json:"identity,omitempty"`
	Key      trust.PublicKey `json:"key"`
	Words    []string        `json:"words"`
	Created  time.Time       `json:"created"`
}
