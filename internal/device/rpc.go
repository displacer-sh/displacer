package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Link kinds, as the daemon's mesh names them.
const (
	// MachineKind is a link to a team machine. It's an agent, so placement
	// and introductions treat it as one.
	MachineKind = mesh.KindAgent
	// ControlKind is a link to a control plane that runs elsewhere. On a
	// laptop it's a hub-like kind: it may call only the RPCs listed for
	// it, and never reaches this laptop's services or punches holes.
	ControlKind = mesh.KindMember
)

// RPCs returns the methods the daemon's mesh answers for the team, by
// the link kinds that may call them: ctl.sync and ctl.env.get for machines
// filling gaps, and ctl.records for the control plane pushing new records.
//
// ctl.sync is open to ControlKind too, because a machine being added over
// the hub calls back on its enrolling link, which has that kind (see
// Options.DialMachine). serveSync checks the caller is a machine of the
// team either way.
func (d *Device) RPCs() map[string]mesh.RPC {
	return map[string]mesh.RPC{
		wire.MCtlSync:    {From: []string{MachineKind, ControlKind}, Serve: d.serveSync},
		wire.MCtlEnvGet:  {From: []string{MachineKind}, Serve: d.serveEnvGet},
		wire.MCtlRecords: {From: []string{ControlKind}, Serve: d.serveRecords},
	}
}

// errNotMachine refuses a caller that isn't a current machine of the team.
var errNotMachine = errors.New("only the team's machines may ask this device")

// machineCaller finds the current machine p connected as, by its TLS
// fingerprint.
func (d *Device) machineCaller(p *tunnel.Peer) (*teamlog.Log, trust.Machine, error) {
	l, err := d.teamLog()
	if err != nil {
		return nil, trust.Machine{}, err
	}
	var m trust.Machine
	var ok bool
	l.View(func(st *trust.State) { m, ok = st.MachineByTLS(p.Fingerprint) })
	if !ok {
		return nil, trust.Machine{}, errNotMachine
	}
	return l, m, nil
}

// serveSync answers a machine's ctl.sync from this device's log.
func (d *Device) serveSync(_ context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	var in wire.CtlSyncParams
	if err := strict(params, &in); err != nil {
		return nil, err
	}
	l, _, err := d.machineCaller(p)
	if err != nil {
		return nil, err
	}
	if in.Team != l.Team() {
		return nil, fmt.Errorf("this device isn't in team %s", in.Team)
	}
	recs := l.Since(in.After, syncBatch)
	if recs == nil {
		recs = []trust.Record{}
	}
	return wire.CtlRecords{Team: l.Team(), Records: recs}, nil
}

// serveEnvGet gives a machine the latest envelope of an environment it is
// a recipient of.
func (d *Device) serveEnvGet(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	var in wire.CtlEnvGetParams
	if err := strict(params, &in); err != nil {
		return nil, err
	}
	l, m, err := d.machineCaller(p)
	if err != nil {
		return nil, err
	}
	var e trust.Env
	var ok bool
	l.View(func(st *trust.State) { e, ok = st.Env(in.Env) })
	if in.Team != l.Team() || !ok || !slices.Contains(e.Recipients, m.Key.ID()) {
		return nil, fmt.Errorf("environment %q isn't sealed to %s", in.Env, m.Name)
	}
	return d.envelope(ctx, l, e)
}

// serveRecords takes in records the control plane pushes, from the team's
// remote control plane only, checked by its pinned fingerprint. On a gap
// it catches up in the background and reports success.
func (d *Device) serveRecords(_ context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	var in wire.CtlRecords
	if err := strict(params, &in); err != nil {
		return nil, err
	}
	d.mu.Lock()
	l, ref := d.log, d.team.Control
	d.mu.Unlock()
	if l == nil || ref.Embedded || p.Fingerprint != ref.Fingerprint {
		return nil, errors.New("records come from this team's control plane only")
	}
	_, err := l.Add(in.Records)
	if !errors.Is(err, teamlog.ErrGap) {
		return nil, err
	}
	d.mu.Lock()
	started := d.goTrackedLocked(func() {
		c, err := d.caller(d.ctx)
		if err == nil {
			err = catchUp(d.ctx, c, l)
		}
		if err != nil {
			d.o.Log.Info("catch up with the control plane", "err", err)
		}
	})
	d.mu.Unlock()
	if !started {
		return nil, errClosed
	}
	return nil, nil
}

// strict decodes b into v: unknown fields and trailing data are errors.
func strict(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("bad params: %w", err)
	}
	if dec.More() {
		return errors.New("bad params: trailing data")
	}
	return nil
}
