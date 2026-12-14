// Package controltest fakes a control plane's enrollment methods
// (invites, requests and their approval) for tests of devices and
// machines that join a team through one. The open core's control.Server
// has no enrollment of its own, so a test plugs [Enroll.Extension] into
// control.Options.Extensions to get a server a node can join.
//
// The fake keeps everything in memory and checks only what those tests
// lean on. It isn't a control plane for people. Anyone with a code may
// ask to join, and an admin may approve a request with any ".add" record
// the team's log takes, whether or not it matches the request. There's no rate limit, no expiry of requests and no audit of
// enrollment.
package controltest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Enroll is the fake enrollment side of one control.Server. Its zero
// value isn't usable: [NewEnroll] makes one. One Enroll serves one
// Server, and it's safe for concurrent use.
type Enroll struct {
	mu      sync.Mutex
	srv     *control.Server
	invites map[string]wire.CtlInviteParams
	reqs    []*wire.CtlEnrollment
	status  map[int64]string
	team    map[int64]string
}

// NewEnroll makes a fake with no invites or requests.
func NewEnroll() *Enroll {
	return &Enroll{invites: map[string]wire.CtlInviteParams{}, status: map[int64]string{}, team: map[int64]string{}}
}

// Extension is a control.Extension that adds the fake's methods to srv:
// ctl.invite, ctl.enroll, ctl.enroll.status, ctl.pending and ctl.resolve.
// Pass it in control.Options.Extensions. It doesn't serve the audit log's
// methods.
func (f *Enroll) Extension(srv *control.Server) map[string]control.Handler {
	f.srv = srv
	return map[string]control.Handler{
		wire.MCtlInvite:       f.invite,
		wire.MCtlEnroll:       f.enroll,
		wire.MCtlEnrollStatus: f.enrollStatus,
		wire.MCtlPending:      f.pending,
		wire.MCtlResolve:      f.resolve,
	}
}

// errNoRequest answers a request ID that's unknown or isn't the caller's.
var errNoRequest = errors.New("control: no such enrollment request")

// invite serves ctl.invite to admins: a random one-time code for the
// params it was made with, lasting a day.
func (f *Enroll) invite(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := control.Decode[wire.CtlInviteParams](params)
	if err != nil {
		return nil, err
	}
	return f.srv.InTeam(ctx, p, wire.MCtlInvite, in.Team, control.AdminOnly, func(*control.Team, control.Who) (any, error) {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		code := hex.EncodeToString(b)
		f.mu.Lock()
		f.invites[code] = in
		f.mu.Unlock()
		return wire.CtlInvite{Code: code, Expires: f.srv.Now().Add(24 * time.Hour)}, nil
	})
}

// enroll serves ctl.enroll to anyone: it redeems a code made for the same
// team and kind, from a certificate the team hasn't used, and records a
// pending request. A machine invite's name, if it has one, overrides the
// name asked for.
func (f *Enroll) enroll(_ context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := control.Decode[wire.CtlEnrollParams](params)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	inv, ok := f.invites[in.Code]
	if !ok || inv.Team != in.Team || inv.Kind != in.Kind || f.srv.TLSInUse(in.Team, p.Fingerprint) {
		return nil, errors.New("control: that code is not valid")
	}
	delete(f.invites, in.Code)
	name := in.Name
	if inv.Kind == wire.CtlKindMachine && inv.Name != "" {
		name = inv.Name
	}
	words := trust.Words(in.Key)
	e := &wire.CtlEnrollment{ID: int64(len(f.reqs) + 1), Kind: in.Kind, Key: in.Key, TLS: p.Fingerprint, Name: name,
		Words: words, Requested: f.srv.Now(), Person: inv.PersonID}
	f.reqs = append(f.reqs, e)
	f.status[e.ID], f.team[e.ID] = wire.CtlPending, in.Team
	return wire.CtlEnrollResult{ID: e.ID, Words: words}, nil
}

// enrollStatus serves ctl.enroll.status to the certificate that made the
// request.
func (f *Enroll) enrollStatus(_ context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := control.Decode[wire.CtlEnrollStatusParams](params)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	e := f.request(in.ID)
	if e == nil || e.TLS != p.Fingerprint {
		return nil, errNoRequest
	}
	return wire.CtlEnrollStatus{Status: f.status[in.ID]}, nil
}

// pending serves ctl.pending to admins: the team's requests still pending.
func (f *Enroll) pending(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := control.Decode[wire.CtlTeamParams](params)
	if err != nil {
		return nil, err
	}
	return f.srv.InTeam(ctx, p, wire.MCtlPending, in.Team, control.AdminOnly, func(*control.Team, control.Who) (any, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		out := []wire.CtlEnrollment{}
		for _, e := range f.reqs {
			if f.team[e.ID] == in.Team && f.status[e.ID] == wire.CtlPending {
				out = append(out, *e)
			}
		}
		return out, nil
	})
}

// resolve serves ctl.resolve to the request's team's admins. Approving
// appends the record given with control.Server.AppendLocked. Unlike a
// real control plane it doesn't check that the record matches the
// request, or that the request is still pending.
func (f *Enroll) resolve(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
	in, err := control.Decode[wire.CtlResolveParams](params)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	e, team := f.request(in.ID), f.team[in.ID]
	f.mu.Unlock()
	if e == nil {
		return nil, errNoRequest
	}
	return f.srv.InTeam(ctx, p, wire.MCtlResolve, team, control.AdminOnly, func(t *control.Team, c control.Who) (any, error) {
		if in.Status == wire.CtlApproved {
			if in.Record == nil || !strings.HasSuffix(in.Record.Kind, ".add") {
				return nil, errors.New("control: approving needs the signed device.add or machine.add record")
			}
			if err := f.srv.AppendLocked(ctx, t, *in.Record, c); err != nil {
				return nil, err
			}
		}
		f.mu.Lock()
		f.status[in.ID] = in.Status
		f.mu.Unlock()
		return wire.CtlEnrollStatus{Status: in.Status}, nil
	})
}

// request is the request with id, or nil. f.mu is held.
func (f *Enroll) request(id int64) *wire.CtlEnrollment {
	if id < 1 || int(id) > len(f.reqs) {
		return nil
	}
	return f.reqs[id-1]
}
