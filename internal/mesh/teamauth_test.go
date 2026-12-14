package mesh

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
)

// A client with no token is let in by TeamAuth when it shows a credential
// TeamAuth accepts for its TLS certificate, and only then.
func TestTeamAuth_Credential_DecidesAdmission(t *testing.T) {
	tests := []struct {
		name     string
		cred     string
		teamAuth bool
		accept   bool
	}{
		{name: "accepted credential", cred: `"good"`, teamAuth: true, accept: true},
		{name: "refused credential", cred: `"bad"`, teamAuth: true},
		{name: "no credential", teamAuth: true},
		{name: "credential, no TeamAuth", cred: `"good"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			agent := newTestNode(t, ctx, "devbox", RoleAgent, "")
			defer agent.Close()
			var gotFP string
			if tt.teamAuth {
				agent.cfg.TeamAuth = func(cred json.RawMessage, node, fp string) (tunnel.Auth, error) {
					gotFP = fp
					if string(cred) != `"good"` {
						return tunnel.Auth{}, errors.New("no")
					}
					return tunnel.Auth{Kind: KindController, Owner: "person123456"}, nil
				}
			}
			addr := agent.listen(t, ctx)
			id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			cfg := tunnel.ClientConfig{Identity: id, Fingerprint: agent.id.Fingerprint, Node: "laptop"}
			if tt.cred != "" {
				cfg.Cred = func() json.RawMessage { return json.RawMessage(tt.cred) }
			}
			p, err := tunnel.DialTCP(ctx, addr, cfg)
			if !tt.accept {
				if err == nil {
					_ = p.Close()
					t.Fatal("client admitted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()
			if gotFP != id.Fingerprint {
				t.Errorf("TeamAuth got fingerprint %q, want the client's TLS certificate", gotFP)
			}
		})
	}
}

// A device TeamAuth admits only to sync may call the RPCs listed for
// KindSync and nothing else.
func TestTeamAuth_Sync_OnlyItsRPCs(t *testing.T) {
	ctx := t.Context()
	agent := newTestNode(t, ctx, "devbox", RoleAgent, "")
	defer agent.Close()
	ok := func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) { return "ok", nil }
	agent.cfg.RPCs = map[string]RPC{"ctl.records": {From: []string{KindSync}, Serve: ok}}
	agent.cfg.TeamAuth = func(json.RawMessage, string, string) (tunnel.Auth, error) {
		return tunnel.Auth{Kind: KindSync}, nil
	}
	addr := agent.listen(t, ctx)
	id, err := tunnel.LoadOrCreateIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: agent.id.Fingerprint, Node: "laptop",
		Cred: func() json.RawMessage { return json.RawMessage(`"newer"`) }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	var out string
	if err := p.Call(ctx, "ctl.records", struct{}{}, &out); err != nil || out != "ok" {
		t.Errorf("ctl.records: %q, %v", out, err)
	}
	if err := p.Call(ctx, "status", struct{}{}, nil); err == nil {
		t.Error("a syncing device called a runtime method")
	}
	if c, err := p.Dial(ctx, "", "proj", "svc", 80); err == nil {
		_ = c.Close()
		t.Error("a syncing device dialed a service")
	}
}
