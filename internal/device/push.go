package device

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// syncBatch is the most records one ctl.records or ctl.sync carries.
const syncBatch = 1000

// pushTimeout bounds one push to one machine.
const pushTimeout = 15 * time.Second

// LinkUp sends a machine that just connected the team's whole log, in
// batches of syncBatch from the start, then the latest envelope of every
// environment it's a recipient of. The device doesn't know the machine's
// head, and the machine skips records it has. The daemon calls LinkUp
// when a link to a team machine comes up. It does nothing for a machine
// that isn't in the team, and stops at the first failed send.
func (d *Device) LinkUp(ctx context.Context, machine string) {
	l, err := d.teamLog()
	if err != nil || d.o.Push == nil {
		return
	}
	var m trust.Machine
	var ok bool
	l.View(func(st *trust.State) { m, ok = st.Machine(machine) })
	if !ok {
		return
	}
	for after := uint64(0); ; {
		recs := l.Since(after, syncBatch)
		if len(recs) == 0 {
			break
		}
		if err := d.push(ctx, m.TLS, wire.MCtlRecords, wire.CtlRecords{Team: l.Team(), Records: recs}); err != nil {
			d.o.Log.Info("send records", "machine", machine, "err", err)
			return
		}
		after = recs[len(recs)-1].Seq
	}
	d.pushEnvelopes(ctx, l, m)
}

// pushEnvelopes sends machine m the envelopes it is a recipient of.
func (d *Device) pushEnvelopes(ctx context.Context, l *teamlog.Log, m trust.Machine) {
	var envs []trust.Env
	l.View(func(st *trust.State) { envs = st.Envs() })
	for _, e := range envs {
		if !slices.Contains(e.Recipients, m.Key.ID()) {
			continue
		}
		env, err := d.envelope(ctx, l, e)
		if err != nil {
			d.o.Log.Info("envelope", "env", e.Name, "err", err)
			continue
		}
		if err := d.push(ctx, m.TLS, wire.MCtlEnvPush, env); err != nil {
			d.o.Log.Info("send envelope", "env", e.Name, "machine", m.Name, "err", err)
		}
	}
}

// push calls method on the node with TLS fingerprint tlsFP through
// Options.Push, bounded by pushTimeout. Callers check Push isn't nil.
func (d *Device) push(ctx context.Context, tlsFP, method string, params any) error {
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	return d.o.Push(ctx, tlsFP, method, params)
}

// pushLoop sends records the log takes in to the team's connected
// machines, in order, until the device closes. When the device makes or
// joins a team, it starts from that log's head: machines get what came
// before when their link comes up (LinkUp).
func (d *Device) pushLoop() {
	var sent uint64
	var team string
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
		grew := l.Changed()
		if l.Team() != team {
			team = l.Team()
			sent, _ = l.Head()
		}
		select {
		case <-grew:
		case <-gen:
			continue
		case <-d.ctx.Done():
			return
		}
		sent = d.pushNew(l, sent)
	}
}

// pushNew pushes l's records after sent to every machine and returns the
// new head. A machine the new records removed is sent them too, so it
// hears of its own removal.
func (d *Device) pushNew(l *teamlog.Log, sent uint64) uint64 {
	recs := l.Since(sent, 0)
	if len(recs) == 0 || d.o.Push == nil {
		return sent
	}
	var machines []trust.Machine
	l.View(func(st *trust.State) { machines = st.Machines() })
	for _, r := range recs {
		if r.Kind != trust.KindMachineRemove {
			continue
		}
		var b trust.MachineRemoveBody
		if json.Unmarshal(r.Body, &b) == nil {
			if m, ok := d.removedMachine(l, b.Name, r.Seq); ok {
				machines = append(machines, m)
			}
		}
	}
	for i := 0; i < len(recs); i += syncBatch {
		batch := recs[i:min(i+syncBatch, len(recs))]
		for _, m := range machines {
			if err := d.push(d.ctx, m.TLS, wire.MCtlRecords, wire.CtlRecords{Team: l.Team(), Records: batch}); err != nil {
				d.o.Log.Debug("push records", "machine", m.Name, "err", err)
			}
		}
	}
	return recs[len(recs)-1].Seq
}

// removedMachine finds the machine that record seq removed, from the
// state just before it.
func (d *Device) removedMachine(l *teamlog.Log, name string, seq uint64) (trust.Machine, bool) {
	st := trust.NewState()
	for _, r := range l.Since(0, int(seq-1)) {
		if err := st.Apply(r); err != nil {
			return trust.Machine{}, false
		}
	}
	return st.Machine(name)
}
