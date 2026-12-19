package cli

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/pairing"
	"displacer.sh/displacer/internal/tunnel"
)

// newHubJoinCmd is `displacer hub join`: this machine joins a hub (relay) with
// the hub's token, so it reaches team machines and control planes behind
// NAT by name.
func newHubJoinCmd(e *env) *cobra.Command {
	var nodeName string
	cmd := &cobra.Command{
		Use:   "join HOST:PORT TOKEN",
		Short: "Join a hub from this machine",
		Long: `Join a hub with its token: the one displacer hub new printed, or the one
the hub printed when it started. The hub proves it holds the token, and the
first connection pins its certificate, so later ones reach the same hub.

The hub relays encrypted traffic and helps nodes connect directly. Once
joined, this machine reaches team machines and control planes on the hub
by name (hub:NAME).

  displacer hub join hub.example.com:7443 9a1e...`,
		Args: cobra.ExactArgs(2),
		PreRun: func(cmd *cobra.Command, _ []string) {
			defaultString(cmd, "node", &nodeName, e.runningNodeName(cmd.Context()))
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return joinHubAt(cmd.Context(), e, nodeName, args[0], args[1])
		},
	}
	cmd.Flags().StringVar(&nodeName, "node", "", "this machine's node name (default the running daemon's, else $DISPLACER_NODE, the saved name or the hostname)")
	return cmd
}

// joinHubAt joins the hub at addr with its token, pinning its certificate,
// and saves the hub and nodeName for the daemon. An addr with no port
// gets the hub's default, 7443.
func joinHubAt(ctx context.Context, e *env, nodeName, addr, token string) error {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		addr = net.JoinHostPort(addr, "7443")
	}
	id, err := tunnel.LoadOrCreateIdentity(daemon.IdentityDir(e.cfg.Dir))
	if err != nil {
		return err
	}
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	fp, err := tunnel.Probe(ctx, conn)
	if err != nil {
		return err
	}
	p, err := tunnel.DialTCP(ctx, addr, tunnel.ClientConfig{Identity: id, Fingerprint: fp, Token: token, Node: nodeName})
	if err != nil {
		return err
	}
	_ = p.Close()
	if err := e.pairs.SaveHub(pairing.Hub{Name: p.Name, Addr: addr, Token: token, Fingerprint: fp}); err != nil {
		return err
	}
	if err := e.pairs.SaveNodeName(nodeName); err != nil {
		return err
	}
	fmt.Printf("joined hub %q at %s as %s\ncertificate fingerprint %s (pinned)\n", p.Name, addr, nodeName, fp)
	return nil
}

// probeViaHub joins hub h with a short-lived mesh node and returns the
// certificate fingerprint of node name as reached through it. The mesh is
// returned (for the caller to close) whenever it was made, even on error.
// It logs nothing: its link chatter isn't the command's output.
func probeViaHub(ctx context.Context, id *tunnel.Identity, nodeName string, h pairing.Hub, name string) (*mesh.Mesh, string, error) {
	m := mesh.New(ctx, mesh.Config{Name: nodeName, Identity: id, Role: mesh.RoleLaptop,
		Log: slog.New(slog.DiscardHandler)})
	if _, err := m.JoinHub(ctx, mesh.HubSpec(h)); err != nil {
		return m, "", fmt.Errorf("hub %s: %w", h.Addr, err)
	}
	if _, err := m.WaitPeer(ctx, h.Name); err != nil {
		return m, "", fmt.Errorf("hub %s: %w", h.Addr, err)
	}
	fp, err := m.ProbeVia(ctx, h.Name, name)
	if err != nil {
		if strings.Contains(err.Error(), "is not connected") {
			return m, "", fmt.Errorf("%s isn't on the hub %s (its agent needs --hub and DISPLACER_HUB_TOKEN, or it is stopped)", name, h.Addr)
		}
		return m, "", fmt.Errorf("reach %s through the hub: %w", name, err)
	}
	return m, fp, nil
}

// newHubForgetCmd is `hub forget`. stateDir is the hub's --state flag. It
// drops everything the hub's node tokens hold about the name too.
func newHubForgetCmd(stateDir *string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "forget NAME",
		Short: "On the hub: release a node name, so a rebuilt machine can take it",
		Long: `Release a node name the hub has pinned to a certificate. A machine that was
rebuilt (a new VM, a wiped state directory) has a new certificate, and the
hub refuses it its old name ("registered with another certificate") until
the name is released. A node comes back to the hub by its pinned
certificate, so releasing its name also shuts it out until it joins again
with a token. Run this on the hub's machine, as the hub's user.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			path := filepath.Join(*stateDir, "pins.json")
			ok, err := mesh.NewFilePins(path).Forget(args[0])
			if err != nil {
				return err
			}
			if err := mesh.NewFileNodeTokens(filepath.Join(*stateDir, nodeTokensFile)).Forget(args[0]); err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%s isn't pinned in %s", args[0], path)
			}
			fmt.Printf("released %s: the next node to join with that name takes it\n", args[0])
			return nil
		},
	}
	return cmd
}
