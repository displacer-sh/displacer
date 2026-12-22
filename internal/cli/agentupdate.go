package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/redact"
	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/selfupdate"
	"displacer.sh/displacer/internal/version"
)

// ExitRestart is the exit status of an agent that installed an update or
// rolled one back: its supervisor (systemd's Restart=always) starts the
// binary now in place.
const ExitRestart = 75

// errRestart ends an agent so its supervisor starts the binary now in place.
var errRestart = errors.New("restarting into another build")

// newAgentUpdateCmd is `displacer agent update`. Its hidden --preflight
// is how an agent tries a new binary before it swaps it in: the binary
// loads the settings and prints its version, and nothing more.
func newAgentUpdateCmd(e *env) *cobra.Command {
	var check, preflight bool
	var stateDir, url string
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update this agent from its release channel now, or say what that would do",
		Long: `Check the release channel in DISPLACER_UPDATE_URL, verify its signature, and
install the newer release in place of this binary. The running agent keeps
its build until it restarts (sudo systemctl --user -M displacer@ restart
displacer-agent, or for an agent running as root, sudo systemctl restart
displacer-agent). An
agent in Kubernetes never replaces itself: this says what its channel
offers, and you update its image.

A running agent checks on its own every DISPLACER_UPDATE_EVERY, and right
away on SIGUSR1 (systemctl kill -s USR1 displacer-agent, with the same
--user -M displacer@ for the account displacer). It restarts
itself after installing.

  displacer agent update            install the newer release
  displacer agent update --check    say what it would do, and change nothing`,
		Args: cobra.NoArgs,
		PreRun: func(cmd *cobra.Command, _ []string) {
			defaultString(cmd, "state", &stateDir, e.cfg.Agent.StateDir)
			defaultString(cmd, "url", &url, e.cfg.Update.URL)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if preflight {
				fmt.Println("displacer", version.String())
				return nil
			}
			return runAgentUpdate(cmd.Context(), e, stateDir, url, check)
		},
	}
	f := cmd.Flags()
	f.BoolVar(&check, "check", false, "say what an update would do, and change nothing")
	f.BoolVar(&preflight, "preflight", false, "load the settings and print the version (what an agent runs a new binary with)")
	_ = f.MarkHidden("preflight")
	f.StringVar(&stateDir, "state", "", "the agent's state directory (default $DISPLACER_AGENT_STATE)")
	f.StringVar(&url, "url", "", "the release channel's manifest (default $DISPLACER_UPDATE_URL)")
	return cmd
}

// runAgentUpdate checks the channel at url and, unless check is set or
// something else updates this agent (holdReason), installs the newer release in place of this
// binary. When the channel's release was verified and then refused, it
// prints why and fails with errSilent.
func runAgentUpdate(ctx context.Context, e *env, stateDir, url string, check bool) error {
	if url == "" {
		return errors.New("no release channel: set DISPLACER_UPDATE_URL (or --url)")
	}
	u, err := agentUpdater(e, stateDir, url)
	if err != nil {
		return err
	}
	p, err := u.Check(ctx)
	switch {
	case errors.Is(err, release.ErrUpToDate):
		fmt.Printf("Up to date: this is %s, and the channel offers %s.\n", version.Version, p.Manifest.Version)
		return nil
	case err != nil:
		if p.Manifest.Version != "" {
			fmt.Printf("Would not update: %v.\n", err)
			return errSilent
		}
		return err
	}
	hold := holdReason(e)
	if check || hold != "" {
		fmt.Printf("This is %s. The channel offers %s (protocol %d, issued %s), signed by a trusted key.\n",
			version.Version, p.Manifest.Version, p.Manifest.Proto, p.Manifest.Issued.Format(time.DateOnly))
		if hold != "" {
			fmt.Printf("This agent doesn't replace itself: %s.\n", hold)
			return nil
		}
		fmt.Printf("It would download %s, check its sha256 %s, and replace this binary.\n", p.URL, p.Artifact.SHA256)
		return nil
	}
	if err := u.Apply(ctx, p); err != nil {
		return err
	}
	fmt.Printf("Installed %s. Restart the agent to run it: sudo systemctl --user -M displacer@ restart displacer-agent (as root: sudo systemctl restart displacer-agent)\n", p.Manifest.Version)
	return nil
}

// holdReason is why this agent leaves its updates to something else, or
// empty when it replaces itself: in Kubernetes its image is what gets
// deployed, and otherwise as for any server process (selfHold).
func holdReason(e *env) string {
	if e.cfg.Agent.Engine == "kubernetes" {
		return "it runs in Kubernetes, where its image is what gets deployed, so update its image"
	}
	return selfHold()
}

// selfHold is why this process, an agent or a hub, can't replace its own
// binary, or empty when it can: a binary a package manager installed is
// that manager's, and one in a directory this process can't write (a hub
// run as a systemd dynamic user) is someone else's.
func selfHold() string {
	if m := selfupdate.ManagedBy(""); m != "" {
		return m + " installed it, so update it with " + selfupdate.UpgradeHint(m)
	}
	exe, err := selfupdate.Exe()
	if err != nil {
		return err.Error()
	}
	if err := selfupdate.CanReplace(exe); err != nil {
		return err.Error() + ", so it can't replace its binary: run it as root (the hub's unit in deploy/linux does) or update it by hand"
	}
	return ""
}

// agentUpdater is the agent's Updater for the channel at url.
func agentUpdater(e *env, stateDir, url string) (*selfupdate.Updater, error) {
	keys, err := release.TrustedKeys(e.cfg.Update.Keys)
	if err != nil {
		return nil, err
	}
	var extra []string
	if e.envFile != "" {
		extra = []string{"--env-file", e.envFile}
	}
	return selfupdate.New(selfupdate.Options{URL: url, Keys: keys, StateDir: stateDir, Log: e.log,
		Preflight: func(ctx context.Context, bin string) (string, error) { return selfupdate.Preflight(ctx, bin, extra...) }})
}

// startUpdates runs a server process's update checks under wg when a
// channel is set, until ctx ends: an agent's or a hub's (what). hold is
// why it leaves installs to something else (holdReason, selfHold), empty
// when it replaces itself. restart ends the process after an install. The
// selfUpdates it returns answers the updates people ask for; it's nil with
// no channel.
func startUpdates(ctx context.Context, e *env, what, stateDir, hold string, wg *sync.WaitGroup, restart func()) *selfUpdates {
	if e.cfg.Update.URL == "" {
		return nil
	}
	install := hold == ""
	up := &selfUpdates{what: what, hold: hold, restart: restart, log: e.log}
	u, err := agentUpdater(e, stateDir, e.cfg.Update.URL)
	if err != nil {
		e.log.Error("update: off", "err", err)
		up.broken = err
		return up
	}
	up.u = u
	if !install {
		e.log.Info("update: this "+what+" reports new releases and never replaces itself", "why", hold)
	}
	now := make(chan struct{}, 1)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGUSR1)
	wg.Go(func() {
		defer signal.Stop(sig)
		for {
			select {
			case <-sig:
				select {
				case now <- struct{}{}:
				default: // a check is already queued
				}
			case <-ctx.Done():
				return
			}
		}
	})
	e.log.Info("update: checking the release channel", "url", redact.URL(e.cfg.Update.URL), "every", e.cfg.Update.Every, "version", version.Version)
	wg.Go(func() {
		u.Run(ctx, e.cfg.Update.Every, now, install, func(to string) {
			e.log.Info("update: exiting so the new build starts", "from", version.Version, "to", to)
			restart()
		})
	})
	return up
}

// restartWhenReplaced ends a server process (restart) when its binary is
// replaced under it, under wg until ctx ends, so it starts the new build:
// a hub and an agent on one server may share /usr/local/bin/displacer, and
// whichever updates it, the other follows. It watches only under init
// (parent PID 1, as systemd runs a unit), where something starts it again;
// run by hand or in a container it leaves the process alone.
func restartWhenReplaced(ctx context.Context, e *env, what string, wg *sync.WaitGroup, restart func()) {
	if os.Getppid() != 1 {
		return
	}
	exe, err := selfupdate.Exe()
	if err != nil {
		e.log.Warn("update: can't watch this binary for a new build", "err", err)
		return
	}
	wg.Go(func() {
		selfupdate.WatchExe(ctx, exe, selfupdate.WatchEvery, func() {
			e.log.Info("update: the binary was replaced, by an update or by hand; exiting so the new build starts",
				"what", what, "exe", exe, "version", version.Version)
			restart()
		})
	})
}

// confirmUpdate marks a new build healthy once the agent has run
// selfupdate.ConfirmAfter, under wg until ctx ends.
func confirmUpdate(ctx context.Context, e *env, trial *selfupdate.Trial, wg *sync.WaitGroup) {
	if trial == nil {
		return
	}
	wg.Go(func() {
		select {
		case <-time.After(selfupdate.ConfirmAfter):
			if err := trial.Confirm(); err != nil {
				e.log.Error("update: confirm", "err", err)
			}
		case <-ctx.Done():
		}
	})
}
