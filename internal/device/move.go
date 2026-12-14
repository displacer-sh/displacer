package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// Steps a test may fail Move at (Device.moveHook): moveStepSwitch comes
// before team.json names the new control plane, and moveStepFinish after
// it, before control.remove.
const (
	moveStepSwitch = "switch"
	moveStepFinish = "finish"
)

// Move moves a team of one's control plane from inside this daemon to
// the one at ref, a standalone control plane that others can reach. Only
// the owner's device, which holds the root key, may. The keys and records
// stay the same, so nothing is enrolled again. In order:
//
//  1. Append the team's whole log to the new control plane. It takes the
//     first records from anyone, since the team has no device there yet,
//     and records after this device's device.add only from this device.
//  2. Sign control.key for the new control plane's key, through the
//     embedded one, and append it to the new one too.
//  3. Copy the environments' envelopes.
//  4. Switch team.json to the new control plane, then close and delete
//     the embedded one.
//  5. Get a certificate from the new control plane, and sign
//     control.remove for every other control key.
//
// Machines get the new records as the log grows. Each step checks what's
// done already, so running Move again finishes a move that failed
// halfway. Before step 4 the embedded control plane still issues
// certificates, and after it the new one does. A team that has switched
// already goes straight to step 5 when ref is the control plane it
// switched to.
func (d *Device) Move(ctx context.Context, ref ControlRef) error {
	if ref.Embedded || ref.Name == "" || ref.Fingerprint == "" {
		return errors.New("move: the control plane needs a name, an address and a certificate fingerprint")
	}
	t, ok := d.Team()
	if !ok {
		return ErrNoTeam
	}
	if _, ok := d.rootKey(); !ok {
		return errors.New("only the team's owner, on the device that holds its root key, may move its control plane")
	}
	k, err := d.adminKey()
	if err != nil {
		return err
	}
	if !t.Control.Embedded {
		if t.Control.Fingerprint != ref.Fingerprint {
			return fmt.Errorf("the team's control plane is %s already", t.Control)
		}
		return d.finishMove(ctx, k)
	}
	if err := d.handOver(ctx, k, ref); err != nil {
		return err
	}
	return d.finishMove(ctx, k)
}

// handOver does Move's steps 1 to 4, holding signMu so no other record is
// signed meanwhile.
func (d *Device) handOver(ctx context.Context, k trust.Key, ref ControlRef) error {
	d.signMu.Lock()
	defer d.signMu.Unlock()
	d.mu.Lock()
	e, t, l := d.ctl, d.team, d.log
	d.mu.Unlock()
	if e == nil || l == nil || !t.Control.Embedded {
		return errors.New("move: the team changed meanwhile; try again")
	}
	devSeq, err := d.onlyDevice(l)
	if err != nil {
		return err
	}
	remote, err := d.callerFor(ctx, ref, nil)
	if err != nil {
		return err
	}
	info, err := remote.Info(ctx, l.Team())
	if err != nil {
		return fmt.Errorf("control plane %s: %w", ref, err)
	}
	if err := pushLog(ctx, remote, l, info.Serves, devSeq); err != nil {
		return err
	}
	local := control.Client{C: e.srv.Local(d.TLS(), d.o.Name)}
	if !l.State().IsControlKey(info.KeyID) {
		body := trust.ControlKeyBody{Key: info.Key}
		if _, err := recordWith(ctx, local, l, k, trust.KindControlKey, body, appendSend, d.o.Now); err != nil {
			return fmt.Errorf("move: control.key: %w", err)
		}
		if err := pushLog(ctx, remote, l, true, devSeq); err != nil {
			return err
		}
	}
	d.copyEnvelopes(ctx, local, remote, l)
	if err := d.moveStep(moveStepSwitch); err != nil {
		return err
	}
	t.Control = ref
	if err := d.setTeam(t, l, nil); err != nil {
		return err
	}
	e.close()
	if err := os.RemoveAll(d.path(controlDir)); err != nil {
		d.o.Log.Warn("delete the embedded control plane", "err", err)
	}
	d.o.Log.Info("team's control plane moved", "team", t.Team, "control", ref.String())
	return nil
}

// finishMove does Move's step 5, and deletes what a failed move left of
// the embedded control plane.
func (d *Device) finishMove(ctx context.Context, k trust.Key) error {
	if err := os.RemoveAll(d.path(controlDir)); err != nil {
		return err
	}
	cert, err := d.RenewCert(ctx)
	if err != nil {
		return fmt.Errorf("certificate from the new control plane: %w", err)
	}
	if err := d.moveStep(moveStepFinish); err != nil {
		return err
	}
	st, err := d.State()
	if err != nil {
		return err
	}
	for _, ck := range st.ControlKeys() {
		if ck.ID() == cert.Signer {
			continue
		}
		if _, err := d.record(ctx, k, trust.KindControlRemove, trust.ControlRemoveBody{Key: ck.ID()}, appendSend); err != nil {
			return fmt.Errorf("move: control.remove: %w", err)
		}
	}
	return nil
}

// moveStep lets a test fail Move at step.
func (d *Device) moveStep(step string) error {
	if d.moveHook == nil {
		return nil
	}
	return d.moveHook(step)
}

// onlyDevice checks that this device is the team's only device, ever,
// and returns the seq of its device.add. The new control plane takes
// records from anyone until the team has a device, and then from current
// devices only: so from this one, once its record is there.
func (d *Device) onlyDevice(l *teamlog.Log) (uint64, error) {
	st := l.State()
	devs := st.Devices()
	if len(devs) != 1 || devs[0].TLS != d.TLS() {
		return 0, errors.New("move: only a team of one, whose only device is this one, can be moved")
	}
	for _, r := range l.Since(0, 0) {
		if r.Kind != trust.KindDeviceAdd {
			continue
		}
		var b trust.DeviceAddBody
		if err := json.Unmarshal(r.Body, &b); err == nil && b.TLS == d.TLS() {
			return r.Seq, nil
		}
	}
	return 0, errors.New("move: this device's record isn't in the log")
}

// pushLog brings the control plane c's copy of the team's log up to l.
// What c has must be the start of l. Records past l's head, from a try
// that failed after appending there, are taken into l. The rest of l is
// appended in order.
//
// When c serves the team but refuses to sync, it has the team but not this
// device yet. pushLog then resends the records up to this device's
// device.add (seq devSeq), which c takes on their signatures alone. Ones c
// has already are refused, and the sync that follows checks what c has
// against l.
func pushLog(ctx context.Context, c control.Client, l *teamlog.Log, serves bool, devSeq uint64) error {
	var have []trust.Record
	if serves {
		var err error
		have, err = fullLog(ctx, c, l.Team())
		if err != nil {
			for _, r := range l.Since(0, int(devSeq)) {
				_, _ = c.Append(ctx, r)
			}
			if have, err = fullLog(ctx, c, l.Team()); err != nil {
				return fmt.Errorf("move: sync with the new control plane: %w", err)
			}
		}
	}
	if _, err := l.Add(have); err != nil {
		return fmt.Errorf("move: the new control plane's log of this team isn't this one: %w", err)
	}
	for _, r := range l.Since(uint64(len(have)), 0) {
		if _, err := c.Append(ctx, r); err != nil {
			return fmt.Errorf("move: append record %d (%s): %w", r.Seq, r.Kind, err)
		}
	}
	return nil
}

// fullLog is every record c has of team.
func fullLog(ctx context.Context, c control.Client, team string) ([]trust.Record, error) {
	var out []trust.Record
	for {
		recs, err := c.Sync(ctx, team, uint64(len(out)))
		if err != nil {
			return nil, err
		}
		if len(recs) == 0 {
			return out, nil
		}
		out = append(out, recs...)
	}
}

// copyEnvelopes stores every environment's current envelope with the new
// control plane, unless it has it. One the embedded control plane lacks
// is logged and skipped: setting the environment again stores a new one.
func (d *Device) copyEnvelopes(ctx context.Context, from, to control.Client, l *teamlog.Log) {
	for _, e := range l.State().Envs() {
		if have, err := to.EnvGet(ctx, l.Team(), e.Name); err == nil && have.Version == e.Version {
			continue
		}
		ce, err := envelopeFrom(ctx, from, l, e)
		if err == nil {
			err = to.EnvPut(ctx, wire.CtlEnvPutParams{Team: l.Team(), Env: e.Name, Version: e.Version, Envelope: ce.Envelope})
		}
		if err != nil {
			d.o.Log.Warn("move: environment not copied; set it again", "env", e.Name, "err", err)
		}
	}
}
