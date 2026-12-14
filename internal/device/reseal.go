package device

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/trust"
)

// resealStale seals every environment again whose envelope names a key
// that is no longer one of its recipients: a removed person's devices, a
// revoked device, a removed machine. Without it a removed key could still
// open the stored envelope until someone ran `displacer env set`. It needs an
// admin key; without one it says which environments still name the key.
// It does not rotate the values: whoever was removed may have read them.
func (d *Device) resealStale(ctx context.Context) error {
	st, err := d.State()
	if err != nil {
		return err
	}
	var stale []string
	for _, e := range st.Envs() {
		want := map[string]bool{}
		for _, r := range recipients(st, envBody(e)) {
			want[r.ID] = true
		}
		if slices.ContainsFunc(e.Recipients, func(id string) bool { return !want[id] }) {
			stale = append(stale, e.Name)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	if _, err := d.adminKey(); err != nil {
		return fmt.Errorf("%s still sealed to the removed key (an admin re-seals with `displacer env set NAME`): %w",
			strings.Join(stale, ", "), err)
	}
	var errs []error
	for _, name := range stale {
		if _, err := d.SetEnv(ctx, EnvChange{Name: name}); err != nil {
			errs = append(errs, fmt.Errorf("re-seal %s: %w", name, err))
			continue
		}
		d.o.Log.Info("environment re-sealed after a removal", "env", name)
	}
	return errors.Join(errs...)
}

// envBody is an environment's settings as an env.set body, for recipients.
func envBody(e trust.Env) trust.EnvSetBody {
	return trust.EnvSetBody{Name: e.Name, MachineTags: e.MachineTags, Laptops: e.Laptops}
}

// afterRemoval re-seals what a removal left sealed to a removed key. The
// removal itself already stands, so a failure here says so.
func (d *Device) afterRemoval(ctx context.Context, what string) error {
	if err := d.resealStale(ctx); err != nil {
		return fmt.Errorf("%s is removed, but its environments aren't re-sealed yet: %w", what, err)
	}
	return nil
}
