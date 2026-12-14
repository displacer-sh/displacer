package machine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// JoinOptions say how to enroll through a control plane.
type JoinOptions struct {
	// Team is the ID of the team to join.
	Team string
	// Code is the one-time code an admin made for this machine.
	Code string
	// Control is how to reach the control plane again. It's kept in
	// team.json once the machine has joined.
	Control ControlInfo
	// Poll is how often to ask whether an admin has answered; 2s if 0.
	Poll time.Duration
	// Words is told the six words to compare with the admin's screen.
	Words func(words []string)
}

// Join enrolls the machine through a control plane reached by c: it
// sends the request with the one-time code, waits until an admin approves
// it, then takes the team's log, which must add this machine. A request
// left waiting by a restart is waited on again rather than sent twice.
func (m *Machine) Join(ctx context.Context, c control.Caller, o JoinOptions) error {
	if o.Poll == 0 {
		o.Poll = 2 * time.Second
	}
	cl := control.Client{C: c}
	p, err := m.request(ctx, cl, o)
	if err != nil {
		return err
	}
	if o.Words != nil {
		o.Words(m.Words())
	}
	if err := m.await(ctx, cl, p, o.Poll); err != nil {
		return err
	}
	recs, err := syncAll(ctx, cl, p.Team)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st, err := m.firstLog(p.Team, recs)
	if err != nil {
		return fmt.Errorf("the control plane's log: %w", err)
	}
	ctl := p.Control
	if err := m.pinLocked(st, recs, &ctl); err != nil {
		return err
	}
	m.o.Log.Info("joined team", "team", st.Team(), "name", st.TeamName(), "control", ctl.Name)
	return nil
}

// request sends the enrollment request, or finds the one already sent.
func (m *Machine) request(ctx context.Context, cl control.Client, o JoinOptions) (pending, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tf.Team != "" {
		return pending{}, fmt.Errorf("this machine is already in team %s", m.tf.Team)
	}
	if p := m.tf.Pending; p != nil && p.Team == o.Team && p.Control.Fingerprint == o.Control.Fingerprint {
		return *p, nil
	}
	if o.Team == "" || o.Code == "" {
		return pending{}, errors.New("joining needs the team and a one-time code")
	}
	res, err := cl.Enroll(ctx, wire.CtlEnrollParams{Team: o.Team, Code: o.Code, Kind: wire.CtlKindMachine,
		Key: m.key.Public(), Name: m.o.Name})
	if err != nil {
		return pending{}, fmt.Errorf("enroll: %w", err)
	}
	if !slices.Equal(res.Words, m.Words()) {
		return pending{}, errors.New("enroll: the control plane shows other words for this machine's key")
	}
	p := pending{Team: o.Team, ID: res.ID, Control: o.Control}
	m.tf.Pending = &p
	m.code = ""
	return p, m.saveLocked()
}

// await polls the request until an admin answers it. A refused or expired
// request is forgotten: joining again needs a new code.
func (m *Machine) await(ctx context.Context, cl control.Client, p pending, poll time.Duration) error {
	for {
		status, err := cl.EnrollStatus(ctx, p.ID)
		if err != nil {
			return fmt.Errorf("enrollment status: %w", err)
		}
		switch status {
		case wire.CtlApproved:
			return nil
		case wire.CtlRefused, wire.CtlExpired:
			m.mu.Lock()
			m.tf.Pending = nil
			err := m.saveLocked()
			m.mu.Unlock()
			return errors.Join(fmt.Errorf("enrollment %s: ask an admin for a new code", status), err)
		}
		select {
		case <-time.After(poll):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Pending is the team and control plane of an enrollment request still
// waiting for an admin, and false if there's none.
func (m *Machine) Pending() (team string, ctl ControlInfo, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tf.Pending == nil {
		return "", ControlInfo{}, false
	}
	return m.tf.Pending.Team, m.tf.Pending.Control, true
}

// syncAll fetches a team's whole log, in at most maxSyncRounds calls.
func syncAll(ctx context.Context, cl control.Client, team string) ([]trust.Record, error) {
	var out []trust.Record
	for range maxSyncRounds {
		var after uint64
		if len(out) > 0 {
			after = out[len(out)-1].Seq
		}
		recs, err := cl.Sync(ctx, team, after)
		if err != nil {
			return nil, fmt.Errorf("sync: %w", err)
		}
		if len(recs) == 0 {
			return out, nil
		}
		out = append(out, recs...)
	}
	return nil, errors.New("sync: too many rounds")
}
