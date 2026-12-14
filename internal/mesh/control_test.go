package mesh

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// stranger connects to addr with a certificate the node has never seen,
// and no token.
func stranger(t *testing.T, ctx context.Context, n testNode, addr, name string) (*tunnel.Peer, error) {
	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		return nil, err
	}
	return tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: n.id.Fingerprint, Node: name})
}

// A control plane admits a node it doesn't know as a client, which may call
// only the RPCs listed for clients. The control plane finds the client by
// its certificate to push to it, and forgets it once it leaves.
func TestControl_UnknownClient_OnlyControlRPCs(t *testing.T) {
	ctx := t.Context()
	ctl := newTestNode(t, ctx, "control", RoleControl, "")
	defer ctl.Close()
	ok := func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) { return "ok", nil }
	ctl.cfg.RPCs = map[string]RPC{
		"ctl.info":   {From: []string{KindClient}, Serve: ok},
		"ctl.enroll": {From: []string{KindClient}, Serve: ok},
		"hubOnly":    {From: []string{KindHub}, Serve: ok},
	}
	addr := ctl.listen(t, ctx)
	p, err := stranger(t, ctx, ctl, addr, "laptop")
	if err != nil {
		t.Fatalf("an unknown client was refused: %v", err)
	}
	defer func() { _ = p.Close() }()

	for _, m := range []string{"ctl.info", "ctl.enroll"} {
		var out string
		if err := p.Call(ctx, m, struct{}{}, &out); err != nil || out != "ok" {
			t.Errorf("%s: %q, %v", m, out, err)
		}
	}
	for _, m := range []string{"hubOnly", "unknown", wire.MIntroduce, wire.MP2P} {
		if err := p.Call(ctx, m, struct{}{}, nil); err == nil {
			t.Errorf("client called %s", m)
		}
	}
	if c, err := p.Dial(ctx, "", "proj", "svc", 80); err == nil {
		_ = c.Close()
		t.Error("client dialed a service")
	}
	if c, err := p.OpenAndWait(ctx, wire.Header{Op: wire.OpRelay, Node: "x"}); err == nil {
		_ = c.Close()
		t.Error("client relayed")
	}

	var got *tunnel.Peer
	for deadline := time.Now().Add(5 * time.Second); got == nil && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		got, _ = ctl.PeerByFingerprint(fingerprintOf(t, ctl, "laptop"))
	}
	if got == nil {
		t.Fatal("no session for the client's certificate")
	}
	_ = p.Close()
	waitGone(t, ctl, "laptop")
	if _, ok := ctl.Spec("laptop"); ok {
		t.Error("link to a client kept after it left")
	}
}

// fingerprintOf is the certificate a connected node shows n.
func fingerprintOf(t *testing.T, n testNode, name string) string {
	t.Helper()
	p, err := n.Peer(name)
	if err != nil {
		return ""
	}
	return p.Fingerprint
}

func TestControl_OtherRoles_RefuseUnknownClients(t *testing.T) {
	for _, role := range []Role{RoleAgent, RoleHub, RoleLaptop} {
		t.Run(string(role), func(t *testing.T) {
			ctx := t.Context()
			n := newTestNode(t, ctx, "n", role, "tok")
			defer n.Close()
			ok := func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) { return "ok", nil }
			n.cfg.RPCs = map[string]RPC{"ctl.info": {From: []string{KindClient}, Serve: ok}}
			addr := n.listen(t, ctx)
			if p, err := stranger(t, ctx, n, addr, "laptop"); err == nil {
				_ = p.Close()
				t.Fatalf("a %s accepted an unknown client", role)
			}
		})
	}
}

func TestControl_ClientName_HeldByAnotherCertificate_Refused(t *testing.T) {
	ctx := t.Context()
	ctl := newTestNode(t, ctx, "control", RoleControl, "")
	defer ctl.Close()
	addr := ctl.listen(t, ctx)
	first, err := stranger(t, ctx, ctl, addr, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctl.Session(ctx, "laptop"); err != nil {
		t.Fatal(err)
	}
	if p, err := stranger(t, ctx, ctl, addr, "laptop"); err == nil {
		_ = p.Close()
		t.Fatal("a second certificate took a connected client's name")
	}
	_ = first.Close()
	waitGone(t, ctl, "laptop")
	p, err := stranger(t, ctx, ctl, addr, "laptop")
	if err != nil {
		t.Fatalf("name not free after the client left: %v", err)
	}
	_ = p.Close()
}
