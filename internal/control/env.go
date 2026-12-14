package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"displacer.sh/displacer/internal/controlstore"
	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// envGet serves ctl.env.get to the team's current devices and machines:
// an environment's latest envelope. The control plane can't open it, and
// the caller checks it against the team's env.set record.
func (s *Server) envGet(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := Decode[wire.CtlEnvGetParams](params)
	if err != nil {
		return nil, err
	}
	return s.InTeam(ctx, p, wire.MCtlEnvGet, in.Team, AnyNode, func(*Team, Who) (any, error) {
		e, err := s.o.Store.Envelope(ctx, in.Team, in.Env)
		if errors.Is(err, controlstore.ErrNotFound) {
			return nil, fmt.Errorf("control: environment %q has no envelope", in.Env)
		}
		if err != nil {
			return nil, err
		}
		return wire.CtlEnvelope{Env: in.Env, Version: e.Version, Envelope: e.Raw}, nil
	})
}

// envPut serves ctl.env.put to admins: it stores an envelope that the
// team's current env.set record for it already names, by version and
// hash, so an admin's device has to sign for an envelope before it's
// served.
func (s *Server) envPut(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := Decode[wire.CtlEnvPutParams](params)
	if err != nil {
		return nil, err
	}
	return s.InTeam(ctx, p, wire.MCtlEnvPut, in.Team, AdminOnly, func(t *Team, c Who) (any, error) {
		raw, err := checkEnvelope(t, in)
		if err != nil {
			return nil, s.Refuse(ctx, p, wire.MCtlEnvPut, in.Team, c.Actor(), err)
		}
		if err := s.o.Store.PutEnvelope(ctx, in.Team, in.Env, in.Version, raw); err != nil {
			if errors.Is(err, controlstore.ErrStaleVersion) {
				return nil, s.Refuse(ctx, p, wire.MCtlEnvPut, in.Team, c.Actor(), err)
			}
			return nil, err
		}
		s.Audit(ctx, in.Team, c.Actor(), "env.put", map[string]any{"env": in.Env, "version": in.Version})
		return nil, nil
	})
}

// checkEnvelope decodes the envelope and checks it against the env.set
// record. It returns the envelope as it will be stored.
func checkEnvelope(t *Team, in wire.CtlEnvPutParams) ([]byte, error) {
	env, ok := t.state.Env(in.Env)
	if !ok {
		return nil, fmt.Errorf("control: no env.set record for environment %q", in.Env)
	}
	var e sealed.Envelope
	if err := strictJSON(in.Envelope, &e); err != nil {
		return nil, fmt.Errorf("control: envelope: %w", err)
	}
	switch {
	case e.Env != in.Env || e.Version != in.Version:
		return nil, errors.New("control: the envelope is for another environment or version")
	case env.Version != in.Version:
		return nil, fmt.Errorf("control: env.set is at version %d, not %d", env.Version, in.Version)
	case e.Hash() != env.SHA256:
		return nil, errors.New("control: the envelope's hash is not the one env.set signed")
	}
	return json.Marshal(e)
}
