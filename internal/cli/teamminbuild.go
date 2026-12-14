package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// newTeamMinBuildCmd is `displacer team min-build`: the oldest displacer
// release the team accepts.
func newTeamMinBuildCmd(e *env) *cobra.Command {
	var unset bool
	cmd := &cobra.Command{
		Use:   "min-build [VERSION]",
		Short: "Show or set the oldest displacer release your team accepts",
		Long: `Show or set the team's minimum build: the oldest displacer release its
devices and machines may run. Raise it once every laptop and server has
moved past a release. Owners and admins only.

Once it's set, the control plane won't renew the certificate of a laptop
that runs an older release, and a server that runs one refuses new
sessions until it's updated. A build without a release number (a
development build like "dev" or a commit) counts as older than any
minimum. You can't set a minimum above the release this laptop runs.

  displacer team min-build            show it
  displacer team min-build 1.4.2      set it
  displacer team min-build --clear    accept every release again`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			if len(args) == 0 && !unset {
				s, err := cl.Team(cmd.Context())
				if err != nil {
					return err
				}
				fmt.Println(orDash(s.MinBuild))
				return nil
			}
			if len(args) == 1 && unset {
				return errors.New("give a VERSION or --clear, not both")
			}
			build := ""
			if !unset {
				build = args[0]
			}
			s, err := cl.SetMinBuild(cmd.Context(), build)
			if err != nil {
				return err
			}
			if s.MinBuild == "" {
				fmt.Printf("team %s accepts every displacer release\n", s.Name)
				return nil
			}
			fmt.Printf("team %s now needs displacer %s or newer\n", s.Name, s.MinBuild)
			return nil
		},
	}
	cmd.Flags().BoolVar(&unset, "clear", false, "remove the minimum")
	return cmd
}
