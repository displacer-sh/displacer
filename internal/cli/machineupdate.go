package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/version"
	"displacer.sh/displacer/internal/wire"
)

func newMachineUpdateCmd(e *env) *cobra.Command {
	var in daemon.MachineUpdateRequest
	cmd := &cobra.Command{
		Use:   "update NAME",
		Short: "Tell a machine's agent to update itself now",
		Long: `Tell a machine's agent to check its release channel now and install the
release it offers. The agent uses its own channel (DISPLACER_UPDATE_URL) and
its own release keys, so this can't make it install anything they didn't
sign. It verifies the release, installs it, restarts, and this waits for it
to come back running the new build. Owners and admins only.

The agent never installs a release below the team's minimum build or one
that can't talk to the laptops it serves. It won't go to an older release
unless you add --allow-downgrade.

  displacer machine update devbox                   install what its channel offers
  displacer machine update devbox --check           say what it would do, and change nothing
  displacer machine update devbox --version 1.4.2   only if its channel offers 1.4.2`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			if !in.Check {
				fmt.Printf("Asking %s to update itself…\n", args[0])
			}
			res, err := cl.UpdateMachine(cmd.Context(), args[0], in)
			if err != nil {
				return err
			}
			msg, ok := describeUpdate(res, in, "displacer machine update "+res.Machine, "displacer-agent")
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

// describeUpdate is what came of update in in words, and whether it went
// as asked. cmd installs what's offered, and unit is the systemd unit
// whose log says why a new build didn't stay up.
func describeUpdate(r daemon.MachineUpdate, in daemon.MachineUpdateRequest, cmd, unit string) (string, bool) {
	switch r.Outcome {
	case wire.UpdateCurrent:
		return fmt.Sprintf("%s is up to date: it runs %s, and its channel offers %s.", r.Machine, r.From, r.Offered), true
	case wire.UpdateAvailable:
		return fmt.Sprintf("%s runs %s. Its channel offers %s, signed by a trusted key: `%s` installs it.",
			r.Machine, r.From, r.Offered, cmd), true
	case daemon.UpdateDone:
		return fmt.Sprintf("%s updated from %s to %s. It confirms the new build once it has run for a minute.", r.Machine, r.From, r.To), true
	case daemon.UpdateRolledBack:
		return fmt.Sprintf("%s installed %s but came back running %s: the new build didn't stay up, so it rolled back. See its log (journalctl -u %s).",
			r.Machine, r.Offered, r.To, unit), false
	case wire.UpdateRefused:
		msg := fmt.Sprintf("%s won't update: %s.", r.Machine, r.Reason)
		asked := in.Version == "" || version.Compare(in.Version, r.Offered) == 0
		if !in.AllowDowngrade && asked && r.Offered != "" && version.Compare(r.Offered, r.From) < 0 {
			msg += fmt.Sprintf(" To go back to %s anyway, add --allow-downgrade.", r.Offered)
		}
		return msg, false
	}
	return fmt.Sprintf("%s answered %q, which this build doesn't know.", r.Machine, r.Outcome), false
}
