package cli

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"path/filepath"
	"sync"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/selfupdate"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/version"
	"displacer.sh/displacer/internal/wire"
)

// hubOpts are `displacer hub`'s flags.
type hubOpts struct {
	listen, stun, name, stateDir string
}

// newHubCmd is `displacer hub`. Its --state is a persistent flag, so the
// subcommands run on the hub's machine find the same state directory.
// Their PersistentPreRunE replaces the root's, so it runs the root's
// bootstrap first and then defaults --state from the settings.
func newHubCmd(e *env) *cobra.Command {
	var o hubOpts
	cmd := &cobra.Command{
		Use:   "hub",
		Short: "Run a hub that relays between nodes",
		Long: `Run a hub on a machine every node can reach. A small VPS is enough. Nodes
join with the hub's token. The hub relays traffic between them, encrypted end
to end, and answers STUN so they can connect directly. It runs no containers.

displacer hub new makes user-data that sets up a hub on a new server with no
SSH, displacer hub join joins a hub from your machine, and displacer hub
update tells the joined hub to update itself. The other subcommands manage the hub's
tokens and pinned names: run them on the hub's machine as the hub's user.

With a release channel in DISPLACER_UPDATE_URL the hub updates itself as an
agent does: it checks every DISPLACER_UPDATE_EVERY, and on SIGUSR1.`,
		Args: cobra.NoArgs,
		PreRun: func(cmd *cobra.Command, _ []string) {
			defaultString(cmd, "listen", &o.listen, e.cfg.Hub.Listen)
			defaultString(cmd, "stun", &o.stun, e.cfg.Hub.STUN)
			defaultString(cmd, "name", &o.name, e.cfg.Hub.Name)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runHub(cmd.Context(), e, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.listen, "listen", "", "TCP address for nodes (default $DISPLACER_HUB_LISTEN or :7443)")
	f.StringVar(&o.stun, "stun", "", "UDP address for STUN (default $DISPLACER_HUB_STUN or :3478)")
	f.StringVar(&o.name, "name", "", "the hub's node name (default $DISPLACER_HUB_NAME or hub)")
	cmd.PersistentFlags().StringVar(&o.stateDir, "state", "", "directory for the hub's key, token and pins (default $DISPLACER_HUB_STATE)")
	cmd.PersistentPreRunE = func(c *cobra.Command, _ []string) error {
		if err := c.Root().PersistentPreRunE(c, nil); err != nil {
			return err
		}
		defaultString(c, "state", &o.stateDir, e.cfg.Hub.StateDir)
		return nil
	}
	cmd.AddCommand(newHubNewCmd(e), newHubJoinCmd(e), newHubUpdateCmd(e), newHubForgetCmd(&o.stateDir), newHubTokenCmd(&o.stateDir))
	return cmd
}

// runHub runs the hub until ctx ends, or until it installs an update, rolls
// one back or finds its binary replaced (errRestart): the mesh's relay on
// o.listen, STUN on o.stun, and its RPCs, the build's (hubRPCs), the
// one-time node tokens it mints for `displacer machine new` and its
// updates (hubUpdateRPCs). It prints how to join it.
func runHub(ctx context.Context, e *env, o hubOpts) error {
	trial, err := selfupdate.Startup(o.stateDir, version.Version, e.log)
	if errors.Is(err, selfupdate.ErrRolledBack) {
		e.log.Error("update: exiting so the old build starts", "err", err)
		return errRestart
	}
	if err != nil {
		e.log.Warn("update: read the update state", "err", err)
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	err = serveHub(ctx, e, o, trial, func() { stop(errRestart) })
	if errors.Is(context.Cause(ctx), errRestart) {
		return errRestart
	}
	return err
}

// serveHub is runHub once its update state is settled. restart ends it so
// its supervisor starts the binary now in place.
func serveHub(ctx context.Context, e *env, o hubOpts, trial *selfupdate.Trial, restart func()) error {
	id, err := tunnel.LoadOrCreateIdentity(o.stateDir)
	if err != nil {
		return err
	}
	token, err := tunnel.LoadOrCreateToken(o.stateDir)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return err
	}
	pc, err := net.ListenPacket("udp", o.stun)
	if err != nil {
		return fmt.Errorf("stun: %w", err)
	}
	_, stunPort, _ := net.SplitHostPort(pc.LocalAddr().String())
	var m *mesh.Mesh
	rpcs, stopExt, err := hubRPCs(ctx, e, o.stateDir, func(n string) (*tunnel.Peer, error) { return m.Peer(n) })
	if err != nil {
		return err
	}
	pins := mesh.NewFilePins(filepath.Join(o.stateDir, "pins.json"))
	nodeTokens := mesh.NewFileNodeTokens(filepath.Join(o.stateDir, nodeTokensFile))
	rpcs[wire.MHubNodeToken] = hubNodeTokenRPC(o.name, nodeTokens, pins)
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, cancel := context.WithCancel(ctx) // ends the updates' goroutines however Listen returns
	defer cancel()
	up := startUpdates(ctx, e, "hub", o.stateDir, selfHold(), &wg, restart)
	restartWhenReplaced(ctx, e, "hub", &wg, restart)
	maps.Copy(rpcs, hubUpdateRPCs(up, nodeTokens, e.cfg.Hub.Shared))
	m = mesh.New(ctx, mesh.Config{Name: o.name, Identity: id, Role: mesh.RoleHub, Token: token,
		Pins: pins, NodeTokens: nodeTokens, STUNPort: stunPort, RPCs: rpcs, Log: e.log})
	defer m.Close()
	defer stopExt()
	sctx, stopSTUN := context.WithCancel(ctx)
	defer stopSTUN()
	wg.Go(func() {
		if err := mesh.ServeSTUN(sctx, pc); err != nil {
			e.log.Error("stun", "err", err)
		}
	})
	e.log.Info("displacer hub starting", "version", version.String(), "name", o.name, "listen", o.listen,
		"stun", o.stun, "fingerprint", id.Fingerprint)
	printHubJoin(o, id, token)
	confirmUpdate(ctx, e, trial, &wg)
	return m.Listen(ctx, ln)
}

// printHubJoin prints the hub's certificate fingerprint and the commands
// nodes join it with, or that its shared token is revoked.
func printHubJoin(o hubOpts, id *tunnel.Identity, token string) {
	if token == "" {
		fmt.Printf("certificate fingerprint %s\n\nthe shared token is revoked: only nodes that joined before, and servers "+
			"`displacer machine new` made, can join. `displacer hub token rotate` turns it back on.\n\n", id.Fingerprint)
		return
	}
	host, port, _ := net.SplitHostPort(o.listen)
	if host == "" {
		host = "<this-host>"
	}
	shown, note := shownToken(token, filepath.Join(o.stateDir, "token"))
	fmt.Printf("certificate fingerprint %s\n\njoin from your machine with:\n\n    displacer hub join %s:%s %s\n\n"+
		"and run agents with:\n\n    DISPLACER_HUB_TOKEN=%s displacer agent --name NAME --hub %s:%s\n\n",
		id.Fingerprint, host, port, shown, shown, host, port)
	fmt.Print(note)
}
