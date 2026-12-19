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

// resealMissing seals every environment again whose envelope leaves out
// a key that should read it: a machine approved, added or tagged after
// the environment was set, a person who joined later, an admin key added
// later, or a policy that grants more. Without it they couldn't open what
// they're meant to until someone ran `displacer env set NAME`. The values
// stay as they are. It needs an admin key and does nothing without one.
// resealMu keeps two runs (a command and the loop) from sealing the same
// environment twice: the second finds nothing left to do.
func (d *Device) resealMissing(ctx context.Context) error {
	if _, err := d.adminKey(); err != nil {
		return nil
	}
	d.resealMu.Lock()
	defer d.resealMu.Unlock()
	st, err := d.State()
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range st.Envs() {
		var missing []string
		for _, r := range recipients(st, envBody(e)) {
			if !slices.Contains(e.Recipients, r.ID) {
				missing = append(missing, r.ID)
			}
		}
		if len(missing) == 0 {
			continue
		}
		if _, err := d.SetEnv(ctx, EnvChange{Name: e.Name}); err != nil {
			errs = append(errs, fmt.Errorf("re-seal %s: %w", e.Name, err))
			continue
		}
		d.o.Log.Info("environment re-sealed to new keys", "env", e.Name, "keys", missing)
	}
	return errors.Join(errs...)
}

// afterAdding re-seals what an addition (a machine, a device, a tag, an
// admin key) should now reach. The addition itself already stands, so a
// failure here says so.
func (d *Device) afterAdding(ctx context.Context, what string) error {
	if err := d.resealMissing(ctx); err != nil {
		return fmt.Errorf("%s, but environments aren't sealed to it yet (an admin re-seals with `displacer env set NAME`): %w", what, err)
	}
	return nil
}

// resealLoop re-seals environments whenever the team's log grows, so an
// addition made somewhere else (an admin in the web app, another admin's
// laptop, a policy change) reaches the new keys as soon as an admin's
// daemon sees it. A device that isn't an admin's does nothing.
func (d *Device) resealLoop() {
	for {
		gen := d.changed()
		l, err := d.teamLog()
		if err != nil {
			select {
			case <-gen:
				continue
			case <-d.ctx.Done():
				return
			}
		}
		if err := d.resealMissing(d.ctx); err != nil {
			d.o.Log.Info("re-seal environments", "err", err)
		}
		select {
		case <-l.Changed():
		case <-gen:
		case <-d.ctx.Done():
			return
		}
	}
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
