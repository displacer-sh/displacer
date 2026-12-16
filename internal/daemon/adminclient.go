package daemon

import (
	"context"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// AdminKeyRequest names a key by its trust key ID.
type AdminKeyRequest struct {
	ID string `json:"id"`
}

// BrowserKeys is the browser keys waiting for the owner's admin.add,
// from a control plane that serves a web app. A cloud build serves it.
func (cl *Client) BrowserKeys(ctx context.Context) ([]wire.CtlBrowserKey, error) {
	var out []wire.CtlBrowserKey
	return out, cl.do(ctx, "GET", "/v1/admin/browser-keys", nil, &out)
}

// AddBrowserKey signs admin.add with the root key for the waiting
// browser key id. A cloud build serves it.
func (cl *Client) AddBrowserKey(ctx context.Context, id string) (wire.CtlBrowserKey, error) {
	var out wire.CtlBrowserKey
	return out, cl.do(ctx, "POST", "/v1/admin/add", AdminKeyRequest{ID: id}, &out)
}

// RemoveAdminKey signs admin.remove with the root key for admin key id.
// A cloud build serves it.
func (cl *Client) RemoveAdminKey(ctx context.Context, id string) (trust.Admin, error) {
	var out trust.Admin
	return out, cl.do(ctx, "POST", "/v1/admin/remove", AdminKeyRequest{ID: id}, &out)
}
