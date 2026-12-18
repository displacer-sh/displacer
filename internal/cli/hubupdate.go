package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// hubUpdateTimeout bounds an update asked of the hub: long enough to
// download a release over a slow channel, as an agent's has no bound but
// its caller's.
const hubUpdateTimeout = 10 * time.Minute

// errHubNoChannel is an update asked of a hub with no release channel.
var errHubNoChannel = errors.New("this hub has no release channel: set DISPLACER_UPDATE_URL in its settings " +
	"(/etc/displacer/hub.env under systemd) and restart it")

// errHubShared is an update asked of a hub that serves more than one team.
var errHubShared = errors.New("this hub serves more than one team, so no member may update it: " +
	"it takes its channel's releases on its own")

// hubUpdateRPCs are the hub's updates for its members (feature
// hubUpdate): what its channel offered at the last check, and an update
// now. A hub knows no team, so it takes them from a member that joined
// with its shared token, the same ones that may mint node tokens; a server
// that joined with a one-time token may only read. up is nil with no
// channel. A shared hub (DISPLACER_HUB_SHARED) takes an update from no
// member at all: one team mustn't restart it, or roll it back to an older
// release, under every other team. It updates on its own timer.
func hubUpdateRPCs(up *selfUpdates, tokens *mesh.FileNodeTokens, shared bool) map[string]mesh.RPC {
	release := func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) {
		if up == nil {
			return (*wire.ReleaseStatus)(nil), nil
		}
		return up.status(), nil
	}
	update := func(ctx context.Context, p *tunnel.Peer, params json.RawMessage) (any, error) {
		if shared {
			return nil, errHubShared
		}
		if joined, err := tokens.JoinedWithToken(p.Name); err != nil || joined {
			if err == nil {
				err = errors.New("a server that joined with a one-time token can't update the hub")
			}
			return nil, err
		}
		if up == nil {
			return nil, errHubNoChannel
		}
		var in wire.UpdateParams
		if len(params) > 0 {
			if err := json.Unmarshal(params, &in); err != nil {
				return nil, err
			}
		}
		up.log.Info("update: asked for by a member", "node", p.Name)
		res, then, err := up.now(ctx, in, "")
		if err != nil || then == nil {
			return res, err
		}
		return mesh.AfterReply{Result: res, Then: then}, nil
	}
	from := []string{mesh.KindMember}
	return map[string]mesh.RPC{
		wire.MHubRelease: {From: from, Serve: release},
		wire.MHubUpdate:  {From: from, Serve: update, Timeout: hubUpdateTimeout},
	}
}

// newHubUpdateCmd is `hub update`, run from a laptop: it asks the joined
// hub to update itself, as `machine update` asks an agent.
func newHubUpdateCmd(e *env) *cobra.Command {
	var in daemon.MachineUpdateRequest
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Tell the joined hub to update itself now",
		Long: `Tell the hub this machine joined to check its release channel now and install
the release it offers. Run it from your laptop: the hub uses its own channel
(DISPLACER_UPDATE_URL) and its own release keys, so this can't make it
install anything they didn't sign. It verifies the release, installs it,
restarts, and this waits for it to come back running the new build. Owners
and admins only.

The hub never installs a release that can't talk to the nodes it relays
for. It won't go to an older release unless you add --allow-downgrade.
The hub checks on its own every DISPLACER_UPDATE_EVERY too.

  displacer hub update                   install what its channel offers
  displacer hub update --check           say what it would do, and change nothing
  displacer hub update --version 1.4.2   only if its channel offers 1.4.2`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			if !in.Check {
				fmt.Println("Asking the hub to update itself…")
			}
			res, err := cl.UpdateHub(cmd.Context(), in)
			if err != nil {
				return err
			}
			res.Machine = "The hub " + res.Machine
			msg, ok := describeUpdate(res, in, "displacer hub update", "displacer-hub")
			fmt.Println(msg)
			if !ok {
				return errSilent
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&in.Check, "check", false, "say what it would do, and change nothing")
	f.StringVar(&in.Version, "version", "", "install only if its channel offers this release")
	f.BoolVar(&in.AllowDowngrade, "allow-downgrade", false, "take a release older than the one it runs")
	f.DurationVar(&in.Wait, "timeout", daemon.DefaultUpdateWait, "how long to wait for it to come back after it restarts")
	return cmd
}
