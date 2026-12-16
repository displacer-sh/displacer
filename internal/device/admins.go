package device

import (
	"context"
	"errors"
	"fmt"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// errNoRoot is anything that needs the team's root key on a device
// without it.
var errNoRoot = errors.New("only the owner's device, which holds the team's root key, may add or remove admin keys")

// BrowserKeys lists the browser keys waiting for admin.add, from a control
// plane that serves a web app (admins).
func (d *Device) BrowserKeys(ctx context.Context) ([]wire.CtlBrowserKey, error) {
	t, ok := d.Team()
	if !ok {
		return nil, ErrNoTeam
	}
	c, err := d.caller(ctx)
	if err != nil {
		return nil, err
	}
	return c.BrowserKeys(ctx, t.Team)
}

// AddAdminKey makes key an admin key of person, signed with the root key,
// so a browser that holds it may sign the team's records. Only the
// owner's device may.
func (d *Device) AddAdminKey(ctx context.Context, person string, key trust.PublicKey) error {
	root, ok := d.rootKey()
	if !ok {
		return errNoRoot
	}
	if _, err := d.record(ctx, root, trust.KindAdminAdd, trust.AdminBody{Person: person, Key: key}, appendSend); err != nil {
		return err
	}
	if err := d.resealFor(ctx, key.ID()); err != nil {
		return fmt.Errorf("the key is added, but environments aren't sealed to it yet: %w", err)
	}
	return nil
}

// RemoveAdminKey stops the admin key with ID id being one, signed with
// the root key, and returns it. Only the owner's device may.
func (d *Device) RemoveAdminKey(ctx context.Context, id string) (trust.Admin, error) {
	root, ok := d.rootKey()
	if !ok {
		return trust.Admin{}, errNoRoot
	}
	st, err := d.State()
	if err != nil {
		return trust.Admin{}, err
	}
	for _, a := range st.Admins() {
		if a.Key.ID() == id {
			_, err := d.record(ctx, root, trust.KindAdminRemove, trust.AdminBody(a), appendSend)
			return a, err
		}
	}
	return trust.Admin{}, fmt.Errorf("no admin key %s", id)
}
