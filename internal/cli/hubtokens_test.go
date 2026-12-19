package cli

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

func TestHubNodeTokenRPC_WhoMayMintWhat(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tokens := mesh.NewFileNodeTokens(filepath.Join(dir, nodeTokensFile))
	pins := mesh.NewFilePins(filepath.Join(dir, "pins.json"))
	if err := pins.Pin("taken", "fp"); err != nil {
		t.Fatal(err)
	}
	// vm-0 is a server that joined with a token of its own.
	tok, err := tokens.Mint("vm-0", "laptop", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Spend("vm-0", tok); err != nil {
		t.Fatal(err)
	}
	rpc := hubNodeTokenRPC("hub", tokens, pins)
	call := func(from string, in wire.HubNodeTokenParams) (wire.HubNodeToken, error) {
		raw, _ := json.Marshal(in)
		res, err := rpc.Serve(t.Context(), &tunnel.Peer{Name: from}, raw)
		if err != nil {
			return wire.HubNodeToken{}, err
		}
		return res.(wire.HubNodeToken), nil
	}
	soon := time.Now().Add(time.Hour)
	tests := []struct {
		name string
		from string
		in   wire.HubNodeTokenParams
		ok   bool
	}{
		{"a laptop mints a free name", "laptop", wire.HubNodeTokenParams{Name: "vm-1", Expires: soon}, true},
		{"a server that joined with a token can't mint", "vm-0", wire.HubNodeTokenParams{Name: "vm-2", Expires: soon}, false},
		{"a registered name isn't free", "laptop", wire.HubNodeTokenParams{Name: "taken", Expires: soon}, false},
		{"the hub's own name", "laptop", wire.HubNodeTokenParams{Name: "hub", Expires: soon}, false},
		{"a bad name", "laptop", wire.HubNodeTokenParams{Name: "-x", Expires: soon}, false},
		{"too long", "laptop", wire.HubNodeTokenParams{Name: "vm-3", Expires: time.Now().Add(30 * 24 * time.Hour)}, false},
		{"another node can't revoke the laptop's", "stranger", wire.HubNodeTokenParams{Name: "vm-1", Revoke: true}, false},
		{"the laptop revokes its own", "laptop", wire.HubNodeTokenParams{Name: "vm-1", Revoke: true}, true},
		{"a laptop mints an open token", "laptop", wire.HubNodeTokenParams{Open: true, Expires: soon}, true},
		{"a server can't mint an open token", "vm-0", wire.HubNodeTokenParams{Open: true, Expires: soon}, false},
		{"an open token isn't revoked", "laptop", wire.HubNodeTokenParams{Open: true, Revoke: true}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := call(tt.from, tt.in)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v, want ok %v", err, tt.ok)
			}
			if tt.ok && tt.in.Open && (got.Token == "" || !slices.Contains(tokens.Tokens("anyone"), got.Token)) {
				t.Errorf("open token %+v isn't on the hub", got)
			}
			if tt.ok && !tt.in.Revoke && !tt.in.Open && (got.Token == "" || tokens.Token(tt.in.Name) != got.Token) {
				t.Errorf("minted %+v, hub has %q", got, tokens.Token(tt.in.Name))
			}
		})
	}
	if tokens.Token("vm-1") != "" {
		t.Error("the revoked token still works")
	}
}
