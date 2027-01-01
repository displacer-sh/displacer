package mesh

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/tunnel"
)

// answer is an extra RPC that answers s, callable by no kind until From is
// set.
func answer(s string) RPC {
	return RPC{From: nil, Serve: func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) { return s, nil }}
}

func TestMesh_ExtraRPC_ByKind_OnlyListedKindsMayCall(t *testing.T) {
	ctx := t.Context()
	hub := newTestNode(t, ctx, "hub", RoleHub, "hubtoken")
	defer hub.Close()
	toHub := answer("from hub")
	toHub.From = []string{KindMember}
	hub.cfg.RPCs = map[string]RPC{"hubOnly": toHub}
	hubAddr := hub.listen(t, ctx)

	agent := newTestNode(t, ctx, "a", RoleAgent, "atoken")
	defer agent.Close()
	fromHub := answer("from agent")
	fromHub.From = []string{KindHub}
	agent.cfg.RPCs = map[string]RPC{"agentOnly": fromHub}
	aAddr := agent.listen(t, ctx)
	// Knowing the hub already, the agent joins with one session. Otherwise it
	// opens one to learn who the hub is and closes it, and the hub could
	// still call the agent on that one.
	if _, err := agent.JoinHub(ctx, HubSpec{Name: "hub", Fingerprint: hub.id.Fingerprint, Addr: hubAddr, Token: "hubtoken"}); err != nil {
		t.Fatal(err)
	}
	laptop := newTestNode(t, ctx, "laptop", RoleLaptop, "")
	defer laptop.Close()
	laptop.AddLink(LinkSpec{Name: "a", Kind: KindAgent, Fingerprint: agent.id.Fingerprint, Token: "atoken",
		Addrs: []string{aAddr}, Dial: true})

	call := func(from testNode, to, method string) (string, error) {
		p, err := from.Session(ctx, to)
		if err != nil {
			t.Fatalf("%s -> %s: %v", from.Name(), to, err)
		}
		var out string
		return out, p.Call(ctx, method, struct{}{}, &out)
	}
	for _, tc := range []struct {
		name         string
		from         testNode
		to, method   string
		want, errHas string
	}{
		{"member calls the hub", agent, "hub", "hubOnly", "from hub", ""},
		{"hub calls the agent", hub, "a", "agentOnly", "from agent", ""},
		// A controller's RPC goes to the runtime (here echo, which answers
		// nothing), never to an RPC listed for the hub.
		{"controller doesn't reach a hub-only method", laptop, "a", "agentOnly", "", ""},
		{"unknown method on the hub", agent, "hub", "nope", "", "may not"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := call(tc.from, tc.to, tc.method)
			if tc.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errHas) {
					t.Fatalf("err = %v, want %q", err, tc.errHas)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
