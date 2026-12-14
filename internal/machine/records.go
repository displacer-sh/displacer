package machine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// maxSyncRounds bounds how many ctl.sync calls one gap may take.
const maxSyncRounds = 1000

// endSyncAfter is how long a caught-up KindSync session stays open, so
// the reply to its last call gets out before it closes.
const endSyncAfter = 250 * time.Millisecond

// RPCs are the methods the machine answers on its mesh, for the agent to
// put in mesh.Config.RPCs. A session that proved the join code may call
// enroll.offer and ctl.records. The team's devices, syncing devices and
// the control plane may call ctl.records and ctl.env.push.
func (m *Machine) RPCs() map[string]mesh.RPC {
	return map[string]mesh.RPC{
		wire.MEnrollOffer: {From: []string{mesh.KindEnroll}, Serve: m.offer},
		wire.MCtlRecords: {From: []string{mesh.KindEnroll, mesh.KindController, mesh.KindSync, mesh.KindControl},
			Serve: m.records},
		wire.MCtlEnvPush: {From: []string{mesh.KindController, mesh.KindSync, mesh.KindControl}, Serve: m.envPush},
	}
}

// offer is enroll.offer: what a device needs to sign machine.add.
func (m *Machine) offer(_ context.Context, _ *tunnel.Peer, _ json.RawMessage) (any, error) {
	if m.JoinCode() == "" {
		return nil, errCodeUsed
	}
	return wire.EnrollOffer{Name: m.o.Name, Key: m.key.Public(), TLS: m.o.TLS, Words: m.Words()}, nil
}

// records is ctl.records: the first log from an enrolling session, or new
// records of the team from anyone allowed to call it.
func (m *Machine) records(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	var in wire.CtlRecords
	if err := strictJSON(params, &in); err != nil {
		return nil, fmt.Errorf("bad records: %w", err)
	}
	if p.Auth.Kind == mesh.KindEnroll {
		if err := m.enroll(in); err != nil {
			return nil, err
		}
		if m.o.Joined != nil {
			m.o.Joined()
		}
		return nil, nil
	}
	team := m.Team()
	if team == "" {
		return nil, errNoTeam
	}
	if in.Team != team {
		return nil, fmt.Errorf("records of team %q, not this machine's", in.Team)
	}
	if err := m.addRecords(ctx, p, in.Records); err != nil {
		m.o.Log.Info("records refused", "from", p.Name, "err", err)
		return nil, err
	}
	if p.Auth.Kind == mesh.KindSync {
		m.endSyncIfCaughtUp(p)
	}
	return nil, nil
}

// addRecords adds recs, first asking c for the ones missing before them.
func (m *Machine) addRecords(ctx context.Context, c control.Caller, recs []trust.Record) error {
	_, err := m.log.Add(recs)
	if !errors.Is(err, teamlog.ErrGap) {
		return err
	}
	if err := m.syncFrom(ctx, c); err != nil {
		return err
	}
	_, err = m.log.Add(recs)
	return err
}

// syncFrom asks c (ctl.sync) for every record after this log's head.
func (m *Machine) syncFrom(ctx context.Context, c control.Caller) error {
	team := m.Team()
	cl := control.Client{C: c}
	for range maxSyncRounds {
		head, _ := m.log.Head()
		recs, err := cl.Sync(ctx, team, head)
		if err != nil {
			return fmt.Errorf("sync: %w", err)
		}
		if len(recs) == 0 {
			return nil
		}
		if _, err := m.log.Add(recs); err != nil {
			return err
		}
		if now, _ := m.log.Head(); now == head {
			return nil
		}
	}
	return errors.New("sync: too many rounds")
}

// endSyncIfCaughtUp closes a KindSync session once its certificate is no
// longer ahead of this log. The device then reconnects and is admitted,
// or not, by its certificate. The close waits endSyncAfter so the reply
// to the call that caught up gets out first.
func (m *Machine) endSyncIfCaughtUp(p *tunnel.Peer) {
	m.mu.Lock()
	c, ok := m.syncCerts[p.Fingerprint]
	m.mu.Unlock()
	behind := true
	if ok {
		m.log.View(func(st *trust.State) {
			_, err := st.VerifyCert(c, p.Fingerprint, m.o.Now())
			behind = errors.Is(err, trust.ErrBehind)
		})
	}
	if ok && behind {
		return
	}
	m.mu.Lock()
	delete(m.syncCerts, p.Fingerprint)
	m.mu.Unlock()
	m.wg.Go(func() {
		select {
		case <-time.After(endSyncAfter):
		case <-m.ctx.Done():
		}
		_ = p.Close()
	})
}

// enroll takes the first log from a session that proved the join code: it
// must verify and add this machine, by its key and TLS certificate.
func (m *Machine) enroll(in wire.CtlRecords) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.code == "" || m.tf.Team != "" {
		return errCodeUsed
	}
	if m.prov != nil && m.prov.Expired(m.o.Now()) {
		return errCodeOld
	}
	st, err := m.firstLog(in.Team, in.Records)
	if err == nil && m.prov != nil && st.Root().ID() != m.prov.Root {
		err = fmt.Errorf("the log is of a team whose root key is %s, and this machine's join credential is for %s",
			st.Root().ID(), m.prov.Root)
	}
	if err != nil {
		m.o.Log.Warn("refused a log offered to join a team", "err", err)
		return err
	}
	if err := m.pinLocked(st, in.Records, nil); err != nil {
		return err
	}
	m.o.Log.Info("joined team", "team", st.Team(), "name", st.TeamName())
	return nil
}

// firstLog checks a whole log offered to a machine joining team: it
// starts at the team record, verifies, and adds this machine.
func (m *Machine) firstLog(team string, recs []trust.Record) (*trust.State, error) {
	if len(recs) == 0 || recs[0].Seq != 1 {
		return nil, errors.New("the log must start at the team record")
	}
	st := trust.NewState()
	for _, r := range recs {
		if err := st.Apply(r); err != nil {
			return nil, err
		}
	}
	if st.Team() != team {
		return nil, fmt.Errorf("the log is of team %q, not %q", st.Team(), team)
	}
	if _, ok := m.self(st); !ok {
		return nil, errors.New("the log doesn't add this machine with its key and TLS certificate")
	}
	return st, nil
}

// pinLocked writes a checked first log and makes its team this
// machine's: the join code is gone. m.mu is held.
func (m *Machine) pinLocked(st *trust.State, recs []trust.Record, ctl *ControlInfo) error {
	if _, err := m.log.Add(recs); err != nil {
		return err
	}
	head, _ := st.Head()
	m.tf = teamFile{Team: st.Team(), Control: ctl, Acted: head}
	m.code = ""
	return m.saveLocked()
}

// strictJSON decodes b into v: unknown fields and trailing data are errors.
func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.More() {
		return errors.New("trailing data")
	}
	return nil
}
