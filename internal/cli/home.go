package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/controller"
)

// newOfflineCmd is `displacer offline`: going home, with every service on
// this machine so it works with no network.
func newOfflineCmd(e *env) *cobra.Command {
	return homeCmd(e, false, &cobra.Command{
		Use:   "offline",
		Short: "Bring every service to this machine",
		Long: `Move every service of this project and its worktrees to this machine, with
their data. Run it before you lose the network, or after.

A server that doesn't answer keeps its data. Its services start here on this
machine's volumes, or on empty ones. A volume already here is kept as
<volume>_before_<date>.

On a team's base, your own base starts here with a copy of main's Postgres
databases. Use --empty to skip the copy.

  displacer offline
  displacer offline --all`,
	})
}

// newOnlineCmd is `displacer online`: back from going home.
func newOnlineCmd(e *env) *cobra.Command {
	return homeCmd(e, true, &cobra.Command{
		Use:   "online",
		Short: "Send services back to their servers",
		Long: `Move each service that offline brought here back to its server, with this
machine's data. The server's copy is kept as <volume>_before_<date>. If a
server still doesn't answer, its services stay here. Run online again later.

  displacer online
  displacer online --all`,
	})
}

// homeCmd fills in cmd as offline, or online when online is set: its
// flags, and a run that moves the project, or every project with --all.
func homeCmd(e *env, online bool, cmd *cobra.Command) *cobra.Command {
	var name string
	var all, empty bool
	cmd.Args = cobra.NoArgs
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx := cmd.Context()
		cl, err := e.runningClient()
		if err != nil {
			return err
		}
		if name == "" && !all {
			if name, err = cl.ResolveProject(ctx, "."); err != nil {
				return err
			}
		}
		what := name
		if all {
			what = "every project"
		}
		if online {
			fmt.Printf("sending %s back to its servers…\n", what)
		} else {
			fmt.Printf("bringing %s to this machine…\n", what)
		}
		rs, err := cl.Home(ctx, name, all, online, controller.HomeOptions{Empty: empty})
		if err != nil {
			return err
		}
		if failed := printHome(rs, online); failed > 0 {
			return fmt.Errorf("%d service(s) didn't move", failed)
		}
		return nil
	}
	cmd.Flags().StringVar(&name, "project", "", "project ID (default: the project in this directory)")
	cmd.Flags().BoolVar(&all, "all", false, "every project")
	if !online {
		cmd.Flags().BoolVar(&empty, "empty", false, "on a team's base, don't copy main's databases")
	}
	return cmd
}

// printHome says what going offline (or online) did and returns how many
// services failed.
func printHome(rs []controller.HomeResult, online bool) int {
	failed := 0
	for _, r := range rs {
		if len(r.Moved)+len(r.Failed) == 0 {
			if online {
				fmt.Printf("%s: nothing to send back\n", r.Instance)
			} else {
				fmt.Printf("%s: already all on this machine\n", r.Instance)
			}
			continue
		}
		fmt.Printf("%s:\n", r.Instance)
		if len(r.Unreachable) > 0 {
			fmt.Printf("  not answering: %s\n", strings.Join(r.Unreachable, ", "))
		}
		for _, m := range r.Moved {
			line := fmt.Sprintf("  %s: %s → %s", m.Service, m.From, m.To)
			if m.Copied > 0 {
				line += fmt.Sprintf(" with %s of data", controller.HumanBytes(m.Copied))
			}
			fmt.Println(line)
			for _, n := range m.Notes {
				fmt.Printf("    %s\n", n)
			}
		}
		for _, f := range r.Failed {
			failed++
			if f.Service == "" {
				fmt.Printf("  failed: %s\n", f.Error)
			} else {
				fmt.Printf("  %s didn't move: %s\n", f.Service, f.Error)
			}
		}
	}
	return failed
}
