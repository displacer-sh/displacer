package control

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// This file is for callers in the control plane's own process that aren't
// nodes of a team, such as a web app whose people sign records in their
// browsers. They hold no TLS identity, so [Server.InTeam] can't identify
// them: they say who they are with [PersonWho] and go through
// [Server.WithTeam]. Every record still passes [trust.State.Apply], so
// nothing here lets anyone do what their keys don't allow.

// Teams lists the IDs of the teams this Server serves, sorted.
func (s *Server) Teams() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.teams))
	for id := range s.teams {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// WithTeam runs fn with team id's lock held and returns what fn returns,
// or [ErrNoTeam] if this Server doesn't serve the team. It's [Server.InTeam]
// for a caller in this process who isn't a node: nothing is checked
// about the caller, so the caller decides who may do what before it
// calls, and appends with a [Who] from [PersonWho]. fn has the same rules
// as InTeam's: it may read [Team.State] and call [Server.AppendLocked],
// [Server.PutEnvelopeLocked], [Server.Refuse] and [Server.Audit], and
// mustn't call InTeam, WithTeam or [Server.TLSInUse].
func (s *Server) WithTeam(ctx context.Context, id string, fn func(t *Team) error) error {
	t := s.teamFor(id)
	if t == nil {
		return ErrNoTeam
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return fn(t)
}

// ErrDeleted is why a team deleted while a call waited for its lock
// refuses that call.
var ErrDeleted = errors.New("control: this team was deleted from this control plane")

// DeleteTeam stops serving team id and deletes what the store holds for
// it (records, envelopes, invites, enrollments), auditing it as by. The
// audit stays. Devices keep their copies of the log, and the device with
// the root key can bring the team back with a team move, which starts it
// again from its first record. A call that waited for the team's lock
// meanwhile is refused with [ErrDeleted]. The caller decides who may: in
// the web app, the team's owner. It returns [ErrNoTeam] for a team this
// Server doesn't serve.
func (s *Server) DeleteTeam(ctx context.Context, id string, by Who) error {
	t := s.teamFor(id)
	if t == nil {
		return ErrNoTeam
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if errors.Is(t.stuck, ErrDeleted) {
		return ErrNoTeam
	}
	seq, _ := t.state.Head()
	if err := s.o.Store.DeleteTeam(ctx, id); err != nil {
		return err
	}
	t.stuck = ErrDeleted
	s.mu.Lock()
	if s.teams[id] == t {
		delete(s.teams, id)
	}
	s.mu.Unlock()
	s.Audit(ctx, id, by.Actor(), "team.delete", map[string]any{"name": t.state.TeamName(), "seq": seq})
	s.o.Log.Info("team deleted", "team", id, "by", by.Actor())
	return nil
}

// PersonWho is a [Who] for person p acting through something other than
// one of their devices, such as a key their browser holds. Its Actor is
// p's identity, as for their devices. It isn't [Who.Known] and isn't
// [Who.Admin], which speak of devices only. Use it with
// [Server.AppendLocked] inside [Server.WithTeam]; whether the record may
// apply is still up to its signature and the team's state.
func PersonWho(p trust.Person) Who { return Who{person: p, web: true} }

// Stuck reports why the team is served its records only, or nil. A stuck
// team refuses every append (see [Team]).
func (t *Team) Stuck() error { return t.stuck }

// PutEnvelopeLocked stores an environment's envelope for by, as
// ctl.env.put does for an admin's device: the team's current env.set
// record must already name its version and hash, so the envelope stored
// is the one a key the team trusts signed for. It audits the put. Call it
// inside [Server.WithTeam] or [Server.InTeam] with the t it was given. A
// refusal is returned, not audited: pass it to [Server.Refuse].
func (s *Server) PutEnvelopeLocked(ctx context.Context, t *Team, by Who, env string, version uint64, envelope json.RawMessage) error {
	in := wire.CtlEnvPutParams{Team: t.state.Team(), Env: env, Version: version, Envelope: envelope}
	raw, err := checkEnvelope(t, in)
	if err != nil {
		return err
	}
	if err := s.o.Store.PutEnvelope(ctx, in.Team, env, version, raw); err != nil {
		return err
	}
	s.Audit(ctx, in.Team, by.Actor(), "env.put", map[string]any{"env": env, "version": version})
	return nil
}
