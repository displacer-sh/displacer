package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// EnvChange changes an environment: values to set and names to unset,
// and, when given, the machine tags it runs on and whether members'
// laptops may run it. A new environment runs on every machine (no tags)
// and on laptops.
type EnvChange struct {
	// Name is the environment's name.
	Name string
	// Set holds values to set, by variable name.
	Set map[string]string
	// Unset names variables to remove.
	Unset []string
	// Tags, when not nil, replaces the machine tags it runs on. Empty
	// means every machine.
	Tags *[]string
	// Laptops, when not nil, sets whether members' laptops may run it.
	Laptops *bool
}

// SetEnv seals an environment's new values to its recipients, appends
// the env.set record that names them, stores the envelope with the
// control plane and sends it to the machines that may run it. Admins
// only. A change with nothing to set or unset seals the current values
// again, to the current recipients. Values are never logged. It returns
// the environment as the log now has it.
func (d *Device) SetEnv(ctx context.Context, ch EnvChange) (trust.Env, error) {
	k, err := d.adminKey()
	if err != nil {
		return trust.Env{}, err
	}
	l, _ := d.teamLog()
	if !trust.ValidEnvName(ch.Name) {
		return trust.Env{}, fmt.Errorf("environment name %q is not valid (lowercase letters, digits, . _ -)", ch.Name)
	}
	values, cur, exists, err := d.openEnv(ctx, l, ch.Name)
	if err != nil {
		return trust.Env{}, err
	}
	maps.Copy(values, ch.Set)
	for _, n := range ch.Unset {
		delete(values, n)
	}
	body := trust.EnvSetBody{Name: ch.Name, MachineTags: []string{}, Laptops: true}
	if exists {
		body.MachineTags, body.Laptops = cur.MachineTags, cur.Laptops
	}
	if ch.Tags != nil {
		body.MachineTags = slices.Sorted(slices.Values(*ch.Tags))
	}
	if ch.Laptops != nil {
		body.Laptops = *ch.Laptops
	}
	st := l.State()
	to := recipients(st, body)
	body.Version = maxEnvVersion(l, ch.Name) + 1
	env, err := sealed.Seal(ch.Name, body.Version, values, to)
	if err != nil {
		return trust.Env{}, err
	}
	body.Recipients, body.SHA256 = env.Recipients, env.Hash()
	if _, err := d.record(ctx, k, trust.KindEnvSet, body, appendSend); err != nil {
		return trust.Env{}, err
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return trust.Env{}, err
	}
	c, err := d.caller(ctx)
	if err != nil {
		return trust.Env{}, err
	}
	put := wire.CtlEnvPutParams{Team: l.Team(), Env: ch.Name, Version: body.Version, Envelope: raw}
	if err := c.EnvPut(ctx, put); err != nil {
		return trust.Env{}, fmt.Errorf("store the envelope: %w", err)
	}
	d.pushEnvelope(ctx, l, wire.CtlEnvelope{Env: ch.Name, Version: body.Version, Envelope: raw}, body.Recipients)
	out, _ := l.State().Env(ch.Name)
	return out, nil
}

// EnvValues opens an environment with this device's key, after checking
// the control plane's envelope is the one its env.set record signed.
func (d *Device) EnvValues(ctx context.Context, name string) (map[string]string, error) {
	l, err := d.teamLog()
	if err != nil {
		return nil, err
	}
	values, _, exists, err := d.openEnv(ctx, l, name)
	if err == nil && !exists {
		err = fmt.Errorf("no environment %q", name)
	}
	return values, err
}

// openEnv opens an environment's current envelope, after checking it is
// the one its env.set record signed. A missing environment is empty.
func (d *Device) openEnv(ctx context.Context, l *teamlog.Log, name string) (map[string]string, trust.Env, bool, error) {
	e, ok := l.State().Env(name)
	if !ok {
		return map[string]string{}, trust.Env{}, false, nil
	}
	ce, err := d.envelope(ctx, l, e)
	if err != nil {
		return nil, e, true, err
	}
	var env sealed.Envelope
	if err := json.Unmarshal(ce.Envelope, &env); err != nil {
		return nil, e, true, err
	}
	d.mu.Lock()
	box := d.key.BoxPrivate()
	d.mu.Unlock()
	defer clear(box)
	values, err := sealed.Open(env, box)
	if errors.Is(err, sealed.ErrNotRecipient) {
		return nil, e, true, fmt.Errorf("environment %s isn't sealed to this device", name)
	}
	return values, e, true, err
}

// envelope fetches an environment's latest envelope from the control
// plane and checks it against its env.set record.
func (d *Device) envelope(ctx context.Context, l *teamlog.Log, e trust.Env) (wire.CtlEnvelope, error) {
	c, err := d.caller(ctx)
	if err != nil {
		return wire.CtlEnvelope{}, err
	}
	return envelopeFrom(ctx, c, l, e)
}

// envelopeFrom fetches an environment's latest envelope from c and checks
// it against its env.set record.
func envelopeFrom(ctx context.Context, c control.Client, l *teamlog.Log, e trust.Env) (wire.CtlEnvelope, error) {
	ce, err := c.EnvGet(ctx, l.Team(), e.Name)
	if err != nil {
		return wire.CtlEnvelope{}, err
	}
	var env sealed.Envelope
	if err := json.Unmarshal(ce.Envelope, &env); err != nil {
		return wire.CtlEnvelope{}, fmt.Errorf("envelope of %s: %w", e.Name, err)
	}
	if env.Env != e.Name || env.Version != e.Version || env.Hash() != e.SHA256 {
		return wire.CtlEnvelope{}, fmt.Errorf("the control plane's envelope of %s isn't the one its env.set record signed", e.Name)
	}
	return ce, nil
}

// pushEnvelope sends an envelope to the recipients that are machines.
func (d *Device) pushEnvelope(ctx context.Context, l *teamlog.Log, ce wire.CtlEnvelope, to []string) {
	if d.o.Push == nil {
		return
	}
	for _, m := range l.State().Machines() {
		if !slices.Contains(to, m.Key.ID()) {
			continue
		}
		if err := d.push(ctx, m.TLS, wire.MCtlEnvPush, ce); err != nil {
			d.o.Log.Debug("send envelope", "env", ce.Env, "machine", m.Name, "err", err)
		}
	}
}

// recipients are who an environment is sealed to: machines with one of
// its tags (every machine if it has none); if laptops may run it, the
// devices of people the policy lets run in it; and every admin key, so
// admins can edit it. A policy that doesn't parse grants no laptop
// anything. They're sorted by key ID.
func recipients(st *trust.State, b trust.EnvSetBody) []sealed.Recipient {
	byID := map[string][]byte{}
	for _, m := range st.Machines() {
		if len(b.MachineTags) == 0 || slices.ContainsFunc(m.Tags, func(t string) bool { return slices.Contains(b.MachineTags, t) }) {
			byID[m.Key.ID()] = m.Key.Box
		}
	}
	if b.Laptops {
		pol, err := policy.Parse(st.Policy())
		if err != nil {
			pol = policy.Policy{}
		}
		for _, dv := range st.Devices() {
			p, ok := st.Person(dv.Person)
			if dv.Revoked || !ok {
				continue
			}
			envs := pol.Environments(policy.Subject{Person: p.ID, Identity: p.Identity, Role: p.Role})
			if slices.Contains(envs, policy.Any) || slices.Contains(envs, b.Name) {
				byID[dv.Key.ID()] = dv.Key.Box
			}
		}
	}
	for _, a := range st.Admins() {
		byID[a.Key.ID()] = a.Key.Box
	}
	out := make([]sealed.Recipient, 0, len(byID))
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		out = append(out, sealed.Recipient{ID: id, Box: byID[id]})
	}
	return out
}

// maxEnvVersion is the highest version an environment of this name has
// had in the log, removed ones included: a new env.set must pass it.
func maxEnvVersion(l *teamlog.Log, name string) uint64 {
	var v uint64
	for _, r := range l.Since(0, 0) {
		if r.Kind != trust.KindEnvSet {
			continue
		}
		var b trust.EnvSetBody
		if json.Unmarshal(r.Body, &b) == nil && b.Name == name {
			v = max(v, b.Version)
		}
	}
	return v
}

// Envs lists the team's environments: their settings and recipients, not
// their values.
func (d *Device) Envs() ([]trust.Env, error) {
	st, err := d.State()
	if err != nil {
		return nil, err
	}
	return st.Envs(), nil
}
