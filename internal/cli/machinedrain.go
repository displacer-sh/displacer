package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

func newMachineDrainCmd(e *env) *cobra.Command {
	var to string
	cmd := &cobra.Command{
		Use:   "drain NAME --to NODE",
		Short: "Move everything of yours off a machine",
		Long: `Move every service of yours on a machine to another: each project's base
services there, and each worktree's own copies. NODE is local for this
machine, or a team machine's name. Names and ports don't change. It goes on
past a service that fails to move and lists those at the end.

  displacer machine drain hetzner-2 --to devbox
  displacer machine drain devbox --to local`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if to == "" {
				return errors.New("say where to move them: --to NODE")
			}
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			res, err := cl.Drain(cmd.Context(), args[0], to)
			if err != nil {
				return err
			}
			for _, m := range res.Moved {
				fmt.Printf("%s: moved %s → %s\n", m.Service, m.From, m.To)
			}
			for _, f := range res.Failed {
				fmt.Printf("%s of %s: not moved: %s\n", f.Service, f.Instance, f.Error)
			}
			switch {
			case len(res.Failed) > 0:
				return fmt.Errorf("%d of %d services not moved", len(res.Failed), len(res.Failed)+len(res.Moved))
			case len(res.Moved) == 0:
				fmt.Printf("nothing of yours runs on %s\n", args[0])
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "the machine to move them to: local, or a team machine's name")
	return cmd
}
