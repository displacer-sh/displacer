package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// newTeamRenameCmd is `displacer team rename`: a new name for the team, as
// a signed record.
func newTeamRenameCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "rename NAME",
		Short: "Give your team a new name",
		Long: `Sign a new name for the team into its log. Every device and machine shows
it once its log reaches the record. The team's ID doesn't change, and
neither do the names a server gave its containers and shared databases.
Owners and admins only.

Laptops and servers read a rename from displacer 0.4.0 on. Set the team's
minimum build to 0.4.0 first (displacer team min-build 0.4.0).

  displacer team rename acme-labs`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			s, err := cl.RenameTeam(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			fmt.Printf("team %s is now named %s\n", s.Team, s.Name)
			return nil
		},
	}
}
