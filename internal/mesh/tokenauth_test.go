package mesh

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// With TokenAuth set, a node that proves the token is what TokenAuth
// says (an enrolling node here), not a controller: it may call only the
// RPCs listed for it. TokenAuth may refuse it too.
func TestTokenAuth_Enroll_OnlyItsRPCs(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "devbox", RoleAgent, "code")
	defer agent.Close()
	var refuse atomic.Bool
	agent.cfg.TokenAuth = func(string, string) (tunnel.Auth, error) {
		if refuse.Load() {
			return tunnel.Auth{}, errors.New("used")
		}
		return tunnel.Auth{Kind: KindEnroll}, nil
	}
	ok := func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) { return "ok", nil }
	agent.cfg.RPCs = map[string]RPC{"enroll.offer": {From: []string{KindEnroll}, Serve: ok}}
	addr := agent.listen(t, ctx)

	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: agent.id.Fingerprint, Token: "code", Node: "olive"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	var out string
	if err := p.Call(ctx, "enroll.offer", struct{}{}, &out); err != nil || out != "ok" {
		t.Errorf("enroll.offer: %q, %v", out, err)
	}
	for _, method := range []string{wire.MStatus, wire.MIntroduce, wire.MP2P} {
		if err := p.Call(ctx, method, struct{}{}, nil); err == nil {
			t.Errorf("an enrolling node called %s", method)
		}
	}
	if c, err := p.Dial(ctx, "", "proj", "svc", 80); err == nil {
		_ = c.Close()
		t.Error("an enrolling node dialed a service")
	}

	refuse.Store(true)
	if p2, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: agent.id.Fingerprint, Token: "code", Node: "olive2"}); err == nil {
		_ = p2.Close()
		t.Error("admitted after TokenAuth refused")
	}
}

// With PeerCheck set, a peer it refuses can't be introduced, and one
// introduced before is refused when it dials in.
func TestPeerCheck_Refuses_IntroductionAndDialIn(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer agent.Close()
	var allowed sync.Map
	agent.cfg.PeerCheck = func(_, fp string) error {
		if v, _ := allowed.Load(fp); v != true {
			return errors.New("not a team machine")
		}
		return nil
	}
	addr := agent.listen(t, ctx)
	pg := newTestNode(t, ctx, "pg", RoleAgent, "")
	defer pg.Close()
	alice, _ := controller(t, ctx, agent, addr, "alice")

	if err := alice.Call(ctx, wire.MIntroduce, wire.Intro{Name: "pg", Fingerprint: pg.id.Fingerprint}, nil); err == nil {
		t.Fatal("introduced a peer PeerCheck refuses")
	}
	allowed.Store(pg.id.Fingerprint, true)
	if err := alice.Call(ctx, wire.MIntroduce, wire.Intro{Name: "pg", Fingerprint: pg.id.Fingerprint}, nil); err != nil {
		t.Fatal(err)
	}
	allowed.Store(pg.id.Fingerprint, false)
	if p, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: pg.id, Fingerprint: agent.id.Fingerprint, Node: "pg"}); err == nil {
		_ = p.Close()
		t.Error("a peer PeerCheck now refuses dialed in")
	}
}

// The control plane a machine dials may call only the RPCs listed for
// KindControl on it: never the runtime.
func TestMesh_KindControl_OnlyItsRPCs(t *testing.T) {
	ctx := t.Context()
	ctl := newTestNode(t, ctx, "control", RoleControl, "")
	defer ctl.Close()
	addr := ctl.listen(t, ctx)
	agent := newTestNode(t, ctx, "devbox", RoleAgent, "")
	defer agent.Close()
	ok := func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) { return "ok", nil }
	agent.cfg.RPCs = map[string]RPC{"ctl.records": {From: []string{KindControl}, Serve: ok}}
	agent.AddLink(LinkSpec{Name: "control", Kind: KindControl, Fingerprint: ctl.id.Fingerprint, Addrs: []string{addr}, Dial: true})
	if _, err := agent.Session(ctx, "control"); err != nil {
		t.Fatal(err)
	}
	p, err := ctl.WaitPeer(ctx, "devbox")
	if err != nil {
		t.Fatal(err)
	}
	var out string
	if err := p.Call(ctx, "ctl.records", struct{}{}, &out); err != nil || out != "ok" {
		t.Errorf("ctl.records: %q, %v", out, err)
	}
	if err := p.Call(ctx, wire.MStatus, struct{}{}, nil); err == nil {
		t.Error("the control plane called the runtime")
	}
	if c, err := p.Dial(ctx, "", "proj", "svc", 80); err == nil {
		_ = c.Close()
		t.Error("the control plane dialed a service")
	}
}

// Disconnect closes every session of one certificate.
func TestMesh_Disconnect_ClosesSessions(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer agent.Close()
	addr := agent.listen(t, ctx)
	alice, aliceID := controller(t, ctx, agent, addr, "alice")
	if _, err := agent.WaitPeer(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if n := agent.Disconnect(aliceID.Fingerprint); n != 1 {
		t.Errorf("closed %d sessions, want 1", n)
	}
	<-alice.Done()
	waitGone(t, agent, "alice")
}
