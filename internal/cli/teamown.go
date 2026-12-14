package cli

import (
	"context"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

// newTeamOwnCmd is `displacer team own`, and newTeamShareCmd its undo:
// whether this checkout uses the team's things (its base on main, its
// shared database servers) or your own. The choice is the person's, kept
// in .displacer/state.json.
func newTeamOwnCmd(e *env) *cobra.Command {
	var fresh bool
	cmd := projectCmd(e, &cobra.Command{
		Use:   "own [SERVICE [NODE]]",
		Short: "Use your own base or database server instead of the team's",
		Long: `Without SERVICE, run your own base instead of the team's base on main. Its
Postgres databases start as a copy of main's. Other volumes start empty.

With SERVICE, run your own server for a database the team shares, on NODE or
where it runs now. Your databases are copied from the team's server. In a
worktree, only the worktree gets its own server.

The choice isn't written to .displacer.yaml. Undo it with displacer team share.

  displacer team own
  displacer team own db devbox`,
		Args: cobra.MaximumNArgs(2),
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		if len(args) == 0 {
			return placeBase(ctx, cl, project, true, fresh)
		}
		return placeService(ctx, cl, project, args[0], nodeArg(args), controller.PlaceOptions{Own: true, Fresh: fresh}, false)
	})
	cmd.Flags().BoolVar(&fresh, "fresh", false, "start with empty databases")
	return cmd
}

func newTeamShareCmd(e *env) *cobra.Command {
	cmd := projectCmd(e, &cobra.Command{
		Use:   "share [SERVICE [NODE]]",
		Short: "Go back to the team's base or database server",
		Long: `Without SERVICE, go back to the team's base. Your own containers are removed
and their volumes kept.

With SERVICE, move it back to the team's server and copy your databases
there. A database that is already there is kept as <name>_kept_<time>. If
the service runs on this machine, give the server as NODE.

  displacer team share
  displacer team share db`,
		Args: cobra.MaximumNArgs(2),
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		if len(args) == 0 {
			return placeBase(ctx, cl, project, false, false)
		}
		return placeService(ctx, cl, project, args[0], nodeArg(args), controller.PlaceOptions{Shared: true}, false)
	})
	return cmd
}

// nodeArg is the optional NODE after SERVICE, "" for where it is.
func nodeArg(args []string) string {
	if len(args) == 2 {
		return args[1]
	}
	return ""
}
