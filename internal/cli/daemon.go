package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/version"
)

func newDaemonCmd(e *env) *cobra.Command {
	var nodeName string
	cmd := &cobra.Command{
		Use:   "daemon",
		Short: "Run the daemon in the foreground",
		Long: `Run the daemon in this terminal. The daemon holds your connections,
projects and routes. displacer up and most other commands start it in the
background when it isn't running. The subcommands start, stop and install
it.

  displacer daemon
  displacer daemon install`,
		Args: cobra.NoArgs,
		PreRun: func(cmd *cobra.Command, _ []string) {
			defaultString(cmd, "node", &nodeName, e.nodeName())
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			e.log.Info("displacer daemon starting", "version", version.String(), "node", nodeName, "dir", e.cfg.Dir)
			d, err := daemon.New(e.cfg, e.pairs, nodeName, e.log)
			if err != nil {
				return err
			}
			envFile, _ := config.EnvFile(e.envFile, os.Getenv)
			d.SetEnvFile(envFile)
			d.Extend(e.ext.Daemon...)
			return d.Run(cmd.Context())
		},
	}
	cmd.Flags().StringVar(&nodeName, "node", "", "this machine's node name (default $DISPLACER_NODE, else the saved name, else the hostname)")
	cmd.AddCommand(newDaemonStartCmd(e), newDaemonStopCmd(e), newDaemonInstallCmd(e), newDaemonUninstallCmd(e))
	return cmd
}

func newDaemonStartCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "Start the daemon in the background",
		Long: `Start the daemon in the background. It logs to daemon.log in the config
directory.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl := e.client()
			if cl.Running() {
				cmd.Println("daemon is already running")
				return nil
			}
			if err := cl.Ensure(e.cfg, e.envFile); err != nil {
				return err
			}
			cmd.Println("daemon started")
			return nil
		},
	}
}

func newDaemonStopCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the daemon",
		Long:  `Stop the daemon. Its projects come back up the next time it starts.`,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cl := e.client()
			if !cl.Running() {
				cmd.Println("daemon is not running")
				return nil
			}
			if err := shutdown(cmd.Context(), cl); err != nil {
				return err
			}
			cmd.Println("daemon stopped")
			return nil
		},
	}
}

// shutdown asks the daemon to stop and waits until it has: tearing down
// projects can take a while.
func shutdown(ctx context.Context, cl *daemon.Client) error {
	if err := cl.Shutdown(ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for cl.Running() {
		select {
		case <-ctx.Done():
			return fmt.Errorf("daemon is still running: %w", ctx.Err())
		case <-t.C:
		}
	}
	return nil
}

// newDaemonInstallCmd is `displacer daemon install`. A daemon already
// running is stopped first, to hand over to the login service.
func newDaemonInstallCmd(e *env) *cobra.Command {
	var print bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Start the daemon at login",
		Long: `Start the daemon at login, with a LaunchAgent on macOS or a systemd user
service on Linux. A daemon that's running now stops, and the login service
starts it again.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			if exe, err = filepath.EvalSymlinks(exe); err != nil {
				return err
			}
			if print {
				path, content, err := daemon.ServiceFile(exe, e.cfg, e.envFile)
				if err != nil {
					return err
				}
				cmd.Printf("# %s\n%s", path, content)
				return nil
			}
			if cl := e.client(); cl.Running() {
				if err := shutdown(cmd.Context(), cl); err != nil {
					return err
				}
			}
			path, err := daemon.Install(exe, e.cfg, e.envFile)
			if err != nil {
				return err
			}
			cmd.Printf("installed %s; the daemon now starts at login\n", path)
			return nil
		},
	}
	cmd.Flags().BoolVar(&print, "print", false, "print the service file instead of installing it")
	return cmd
}

func newDaemonUninstallCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall",
		Short: "Stop starting the daemon at login",
		Long: `Stop the login service that displacer daemon install set up, and remove
it. This stops the daemon too.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, err := daemon.Uninstall(e.cfg)
			if err != nil {
				return err
			}
			cmd.Printf("removed %s\n", path)
			return nil
		},
	}
}
