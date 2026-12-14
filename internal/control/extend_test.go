package control

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/controlstore"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

func TestNew_NoExtensions_ServesNoEnrollment(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	for _, m := range []string{wire.MCtlEnroll, wire.MCtlInvite, wire.MCtlPending, wire.MCtlResolve, wire.MCtlAuditList} {
		err := f.srv.Local(fpOwner, "olive").Call(f.ctx, m, struct{}{}, nil)
		if err == nil || !strings.Contains(err.Error(), "unknown method") {
			t.Errorf("%s: %v; want an unknown method", m, err)
		}
	}
}

func TestNew_Extension_AddsMethodsCheckedInTeam(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	var srv *Server
	ext := func(s *Server) map[string]Handler {
		srv = s
		return map[string]Handler{"ext.who": func(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
			in, err := Decode[wire.CtlTeamParams](params)
			if err != nil {
				return nil, err
			}
			return s.InTeam(ctx, p, "ext.who", in.Team, AdminOnly, func(_ *Team, c Who) (any, error) { return c.Actor(), nil })
		}}
	}
	store, err := controlstore.Open(f.ctx, filepath.Join(t.TempDir(), "control.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	s, err := New(f.ctx, Options{Store: store, Key: f.key, Log: slog.New(slog.DiscardHandler), Extensions: []Extension{ext}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if srv != s || s.Store() != store {
		t.Fatal("the extension wasn't given the server")
	}
	var got string
	if err := s.Local(fpOwner, "olive").Call(f.ctx, "ext.who", wire.CtlTeamParams{Team: f.team}, &got); err == nil {
		t.Fatalf("a team this server doesn't serve answered %q", got)
	}
	if err := s.Local(fpOwner, "olive").Call(f.ctx, "ext.who", map[string]any{"team": f.team, "extra": 1}, &got); err == nil {
		t.Fatal("params with an unknown field were decoded")
	}

	taken := func(*Server) map[string]Handler { return map[string]Handler{wire.MCtlSync: nil} }
	if _, err := New(f.ctx, Options{Store: store, Key: f.key, Extensions: []Extension{taken}}); err == nil {
		t.Fatal("an extension took a method the server serves")
	}
}

// withExtension replaces f's server with one on the same store that
// serves ext too.
func (f *fixture) withExtension(ext Extension) {
	f.t.Helper()
	f.srv.Close()
	srv, err := New(f.ctx, Options{Store: f.store, Key: f.key, Name: "control", Now: f.srv.o.Now,
		Log: slog.New(slog.DiscardHandler), Push: f.push, Extensions: []Extension{ext}})
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(srv.Close)
	f.srv = srv
}

func TestInTeam_FromExtension_IdentifiesAndChecksCaller(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	f.withExtension(func(s *Server) map[string]Handler {
		serve := func(method string, need Access) Handler {
			return func(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
				in, err := Decode[wire.CtlTeamParams](params)
				if err != nil {
					return nil, err
				}
				return s.InTeam(ctx, p, method, in.Team, need, func(t *Team, c Who) (any, error) {
					return c.Actor() + " in " + t.State().TeamName(), nil
				})
			}
		}
		return map[string]Handler{"ext.admin": serve("ext.admin", AdminOnly), "ext.any": serve("ext.any", AnyNode)}
	})
	cases := []struct {
		method, caller string
		want           string
		refused        error
	}{
		{"ext.admin", fpOwner, "olive@acme.dev in Acme", nil},
		{"ext.admin", fpMember, "", ErrNotAllowed},
		{"ext.admin", fpMachine, "", ErrNotAllowed},
		{"ext.any", fpMember, "mel@acme.dev in Acme", nil},
		{"ext.any", fpMachine, "machine:devbox in Acme", nil},
		{"ext.any", fpNobody, "", ErrNotAllowed},
	}
	for _, c := range cases {
		var got string
		err := f.srv.Local(c.caller, "node").Call(f.ctx, c.method, wire.CtlTeamParams{Team: f.team}, &got)
		if c.refused != nil {
			if !errors.Is(err, c.refused) {
				t.Errorf("%s as %s: %q, %v; want %v", c.method, c.caller[:6], got, err, c.refused)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s as %s: %q, %v; want %q", c.method, c.caller[:6], got, err, c.want)
		}
	}
	err := f.srv.Local(fpOwner, "node").Call(f.ctx, "ext.any", wire.CtlTeamParams{Team: fp("no such team")}, nil)
	if !errors.Is(err, ErrNoTeam) {
		t.Errorf("unserved team: %v, want ErrNoTeam", err)
	}
	refusals := 0
	for _, e := range f.audited() {
		if e.Action == "refused" && strings.Contains(string(e.Detail), `"method":"ext.admin"`) {
			refusals++
		}
	}
	if refusals != 2 {
		t.Errorf("%d ext.admin refusals audited, want 2", refusals)
	}
}

func TestServer_ServesAndTLSInUse_FollowTheLog(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	if !f.srv.Serves(f.team) || f.srv.Serves(fp("no such team")) {
		t.Fatal("Serves doesn't match the teams loaded")
	}
	f.add(fpOwner, f.admin, trust.KindDeviceRevoke, trust.DeviceRevokeBody{ID: f.memDevID})
	f.add(fpOwner, f.admin, trust.KindMachineRemove, trust.MachineRemoveBody{Name: "devbox"})
	cases := []struct {
		name, team, fp string
		want           bool
	}{
		{"current device", f.team, fpOwner, true},
		{"revoked device", f.team, fpMember, true},
		{"removed machine", f.team, fpMachine, false},
		{"never seen", f.team, fpNobody, false},
		{"team not served", fp("no such team"), fpOwner, false},
	}
	for _, c := range cases {
		if got := f.srv.TLSInUse(c.team, c.fp); got != c.want {
			t.Errorf("%s: TLSInUse = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDecode_StrictParams_RefusesExtras(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, in string
		ok       bool
	}{
		{"known fields", `{"team":"t"}`, true},
		{"unknown field", `{"team":"t","extra":1}`, false},
		{"trailing data", `{"team":"t"} {}`, false},
		{"not JSON", `team`, false},
	}
	for _, c := range cases {
		got, err := Decode[wire.CtlTeamParams](json.RawMessage(c.in))
		if (err == nil) != c.ok {
			t.Errorf("%s: Decode = %+v, %v; want ok %v", c.name, got, err, c.ok)
		}
		if c.ok && got.Team != "t" {
			t.Errorf("%s: Decode = %+v", c.name, got)
		}
	}
}
