package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// nodeTokensFile is where a hub keeps its one-time node tokens, in its
// state directory. A hub has two kinds of token: the shared one every node
// may join with (the file token there, empty once revoked), and one-time
// ones for one name each, which laptops ask for with MHubNodeToken
// (`displacer machine new`).
const nodeTokensFile = "node-tokens.json"

// hubNodeTokenRPC answers MHubNodeToken for members. A node that itself
// joined with a node token (a server `machine new` made) may not mint, so
// a compromised server can't let others in. Nor may anyone mint a name
// that's pinned already: it belongs to the node that registered it. An
// open token (a teammate's invite) names no node.
func hubNodeTokenRPC(hubName string, tokens *mesh.FileNodeTokens, pins *mesh.FilePins) mesh.RPC {
	serve := func(_ context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
		var in wire.HubNodeTokenParams
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, err
		}
		if in.Revoke {
			if in.Open {
				return nil, errors.New("an open token isn't revoked: it expires with its invite")
			}
			if !tunnel.ValidName(in.Name) {
				return nil, fmt.Errorf("%q can't be a node name here", in.Name)
			}
			return wire.HubNodeToken{Name: in.Name}, tokens.Revoke(in.Name, p.Name)
		}
		if joined, err := tokens.JoinedWithToken(p.Name); err != nil || joined {
			if err == nil {
				err = errors.New("a server that joined with a one-time token can't ask for more")
			}
			return nil, err
		}
		if in.Open {
			tok, err := tokens.MintOpen(p.Name, in.Expires)
			if err != nil {
				return nil, err
			}
			return wire.HubNodeToken{Token: tok, Expires: in.Expires.UTC()}, nil
		}
		if !tunnel.ValidName(in.Name) || in.Name == hubName {
			return nil, fmt.Errorf("%q can't be a node name here", in.Name)
		}
		if fp, err := pins.Fingerprint(in.Name); err != nil || fp != "" {
			if err == nil {
				err = fmt.Errorf("a node named %s is already registered on this hub; if it's gone, run `displacer hub forget %s` on the hub", in.Name, in.Name)
			}
			return nil, err
		}
		tok, err := tokens.Mint(in.Name, p.Name, in.Expires)
		if err != nil {
			return nil, err
		}
		return wire.HubNodeToken{Name: in.Name, Token: tok, Expires: in.Expires.UTC()}, nil
	}
	return mesh.RPC{From: []string{mesh.KindMember}, Serve: serve}
}

// newHubTokenCmd is `hub token`, run on the hub's machine. stateDir is the
// hub's --state flag.
func newHubTokenCmd(stateDir *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "token",
		Short: "On the hub: rotate or revoke the shared token new nodes join with",
		Long: `Rotate or revoke the hub's shared token. Run these on the hub's machine, as
the hub's user, then restart the hub.

Nodes that already joined come back by their pinned certificates, so they
keep working either way. The token only lets new nodes join. To shut out a
node that already joined, release its name with displacer hub forget NAME.

Servers made with displacer machine new join with their own one-time
tokens, so they don't need the shared one.`,
	}
	rotate := &cobra.Command{
		Use:   "rotate",
		Short: "Make a new shared token; the old one stops working",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			raw := make([]byte, 24)
			if _, err := rand.Read(raw); err != nil {
				return err
			}
			path := filepath.Join(*stateDir, "token")
			if err := os.WriteFile(path, []byte(hex.EncodeToString(raw)), 0o600); err != nil {
				return err
			}
			fmt.Printf("wrote a new token to %s. Restart the hub for it to take effect.\n", path)
			return nil
		},
	}
	revoke := &cobra.Command{
		Use:   "revoke",
		Short: "Turn the shared token off: no new node joins without a one-time token",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			path := filepath.Join(*stateDir, "token")
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				return err
			}
			fmt.Printf("emptied %s. Restart the hub for it to take effect. `displacer hub token rotate` turns it back on.\n", path)
			return nil
		},
	}
	cmd.AddCommand(rotate, revoke)
	return cmd
}
