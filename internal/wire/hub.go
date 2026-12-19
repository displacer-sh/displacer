package wire

import (
	"log/slog"
	"time"
)

// MHubNodeToken: laptop -> hub, HubNodeTokenParams -> HubNodeToken
// (FeatHubNodeTokens). A one-time hub token that only a node named Name
// may register with, for a new server's user-data (`displacer machine
// new`). Once that node has registered, its certificate is what lets it
// back in and the token is spent. With Revoke set it drops an unspent
// token instead and answers an empty HubNodeToken. With Open set
// (FeatHubOpenTokens) the token lets any one free name register, once,
// for a teammate's laptop joining from an invite; Name is empty then.
const MHubNodeToken = "hubNodeToken"

// HubNodeTokenParams asks a hub for a token for node Name, good until
// Expires, or with Revoke, to drop it.
type HubNodeTokenParams struct {
	Name    string    `json:"name"`
	Expires time.Time `json:"expires,omitzero"`
	Revoke  bool      `json:"revoke,omitempty"`
	Open    bool      `json:"open,omitempty"`
}

// HubNodeToken is a hub's one-time token for node Name.
type HubNodeToken struct {
	Name    string    `json:"name"`
	Token   string    `json:"token,omitempty"`
	Expires time.Time `json:"expires,omitzero"`
}

// LogValue keeps the token out of logs.
func (t HubNodeToken) LogValue() slog.Value {
	return slog.GroupValue(slog.String("name", t.Name), slog.Time("expires", t.Expires))
}
