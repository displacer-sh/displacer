package control

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// maxSync is the most records one ctl.sync returns; callers ask again.
const maxSync = 1000

// info serves ctl.info to anyone: the control plane's name and key, and
// whether it serves the team asked about.
func (s *Server) info(_ context.Context, _ *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := Decode[wire.CtlInfoParams](params)
	if err != nil {
		return nil, err
	}
	out := wire.CtlInfo{Name: s.o.Name, Key: s.o.Key.Public(), KeyID: s.o.Key.ID()}
	if in.Team != "" {
		out.Serves = s.teamFor(in.Team) != nil
	}
	return out, nil
}

// sync serves ctl.sync to the team's current devices and machines: up to
// maxSync records after the given seq. A newly approved node may sync
// straight away, since its device.add or machine.add is in the log by
// the time the request is approved.
func (s *Server) sync(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := Decode[wire.CtlSyncParams](params)
	if err != nil {
		return nil, err
	}
	return s.InTeam(ctx, p, wire.MCtlSync, in.Team, AnyNode, func(*Team, Who) (any, error) {
		recs, err := s.o.Store.Records(ctx, in.Team, in.After, maxSync)
		if err != nil {
			return nil, err
		}
		out := wire.CtlRecords{Team: in.Team, Records: make([]trust.Record, 0, len(recs))}
		for _, sr := range recs {
			var r trust.Record
			if err := json.Unmarshal(sr.Raw, &r); err != nil {
				return nil, fmt.Errorf("control: stored record %d: %w", sr.Seq, err)
			}
			out.Records = append(out.Records, r)
		}
		return out, nil
	})
}

// appendRPC serves ctl.append: a team's first record creates it (see
// genesis), and any later one is checked and appended under the team's
// lock by an Appender.
func (s *Server) appendRPC(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := Decode[wire.CtlAppendParams](params)
	if err != nil {
		return nil, err
	}
	r := in.Record
	if s.teamFor(r.Team) == nil {
		return s.genesis(ctx, p, r)
	}
	return s.InTeam(ctx, p, wire.MCtlAppend, r.Team, Appender, func(t *Team, c Who) (any, error) {
		if err := s.AppendLocked(ctx, t, r, c); err != nil {
			return nil, s.Refuse(ctx, p, wire.MCtlAppend, r.Team, c.Actor(), err)
		}
		seq, hash := t.state.Head()
		return wire.CtlAppendResult{Seq: seq, Hash: hash}, nil
	})
}

// genesis creates a team from its first record. Anyone may: team IDs are
// random, and the record pins the root key that signs everything after.
func (s *Server) genesis(ctx context.Context, p *tunnel.Peer, r trust.Record) (any, error) {
	if r.Kind != trust.KindTeam || r.Seq != 1 || !trust.ValidID(r.Team) {
		return nil, s.Refuse(ctx, p, wire.MCtlAppend, "", "",
			fmt.Errorf("%w; a new team starts with its team record, seq 1, under a random ID", ErrNoTeam))
	}
	st := trust.NewState()
	if err := st.Apply(r); err != nil {
		return nil, s.Refuse(ctx, p, wire.MCtlAppend, "", "", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.teams[r.Team] != nil {
		return nil, s.Refuse(ctx, p, wire.MCtlAppend, r.Team, "", errors.New("control: the team exists"))
	}
	if err := s.store(ctx, r); err != nil {
		return nil, err
	}
	s.teams[r.Team] = &Team{state: st}
	s.Audit(ctx, r.Team, "tls:"+short(p.Fingerprint), "team.create",
		map[string]any{"name": st.TeamName(), "root": st.Root().ID(), "tls": p.Fingerprint})
	s.o.Log.Info("team created", "team", r.Team, "tls", short(p.Fingerprint))
	seq, hash := st.Head()
	return wire.CtlAppendResult{Seq: seq, Hash: hash}, nil
}

// AppendLocked appends r to team t's log on behalf of by. It checks r
// against a copy of t's state, stores it, applies it, audits it and
// pushes it in the background to the team's other nodes, including those
// r removes. A policy record's document must also parse.
//
// Call it only inside [Server.InTeam]'s fn, with the t and Who that fn
// was given: it needs t's lock held. An extension uses it to append a
// record an admin signed, such as the device.add or machine.add that
// approves an enrollment request. It returns the error that refused r,
// without logging or auditing it, so the caller passes it to
// [Server.Refuse]. A stuck team refuses every record.
//
// Applying to t after storing can't fail, since the copy already took r,
// so the store and t's state stay in step.
func (s *Server) AppendLocked(ctx context.Context, t *Team, r trust.Record, by Who) error {
	if t.stuck != nil {
		return t.stuck
	}
	if r.Kind == trust.KindPolicy {
		var b trust.PolicyBody
		if err := json.Unmarshal(r.Body, &b); err != nil {
			return fmt.Errorf("control: policy record: %w", err)
		}
		if _, err := policy.Parse([]byte(b.Document)); err != nil {
			return fmt.Errorf("control: policy record: %w", err)
		}
	}
	trial := t.state.Clone()
	if err := trial.Apply(r); err != nil {
		return err
	}
	if err := s.store(ctx, r); err != nil {
		return err
	}
	before := nodes(t.state)
	if err := t.state.Apply(r); err != nil {
		return err
	}
	s.Audit(ctx, r.Team, by.Actor(), "record", map[string]any{"seq": r.Seq, "kind": r.Kind, "signer": r.Signer})
	targets := slices.DeleteFunc(union(before, nodes(t.state)), func(fp string) bool { return fp == by.fp })
	s.push(r, targets)
	return nil
}

// store appends r to the store's log. The write ignores ctx's
// cancellation, so a caller that hangs up doesn't abort an append that
// was already checked.
func (s *Server) store(ctx context.Context, r trust.Record) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	hash, err := hex.DecodeString(r.Hash())
	if err != nil {
		return err
	}
	prev, err := hex.DecodeString(r.Prev)
	if err != nil {
		return fmt.Errorf("control: record %d: prev is not hex", r.Seq)
	}
	if err := s.o.Store.AppendRecord(context.WithoutCancel(ctx), r.Team, r.Seq, hash, prev, raw); err != nil {
		return fmt.Errorf("control: store record %d: %w", r.Seq, err)
	}
	return nil
}
