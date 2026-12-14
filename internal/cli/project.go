package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

// projectCmd builds a command that acts on one running project: the one
// named with --project, else the running project containing this directory.
func projectCmd(e *env, cmd *cobra.Command, run func(ctx context.Context, cl *daemon.Client, project string, args []string) error) *cobra.Command {
	var name string
	cmd.Flags().StringVar(&name, "project", "", "project ID (default: the project in this directory)")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		cl, err := e.runningClient()
		if err != nil {
			return err
		}
		if name == "" {
			if name, err = cl.ResolveProject(ctx, "."); err != nil {
				return err
			}
		}
		return run(ctx, cl, name, args)
	}
	return cmd
}

func newPsCmd(e *env) *cobra.Command {
	var name string
	var all bool
	cmd := &cobra.Command{
		Use:     "ps",
		Aliases: []string{"status"},
		Short:   "Show where each service runs",
		Long: `Show each service's node, state and ports, and the advice for this
project. Run displacer sync to apply the advice. With --all, list every
project and the daemon's link to each team machine instead.

  displacer ps
  displacer ps --all`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			cl, err := e.runningClient()
			if err != nil {
				return err
			}
			if all {
				if name != "" {
					return errors.New("--all lists every project; leave out --project")
				}
				return printInfo(ctx, cl)
			}
			if name == "" {
				if name, err = cl.ResolveProject(ctx, "."); err != nil {
					return err
				}
			}
			st, err := cl.Status(ctx, name)
			if err != nil {
				return err
			}
			printStatus(st)
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "project", "", "project ID (default: the project in this directory)")
	cmd.Flags().BoolVarP(&all, "all", "a", false, "list every project, and each server's link")
	return cmd
}

func newLogsCmd(e *env) *cobra.Command {
	var name string
	var tail int
	var follow, all, asJSON bool
	cmd := &cobra.Command{
		Use:   "logs [SERVICE]",
		Short: "Show a service's logs, or displacer's events",
		Long: `With SERVICE, print its recent logs from the node it runs on. Without
SERVICE, print displacer's events for the project, such as moves and builds.
The daemon keeps its events on disk (see DISPLACER_EVENTS_* in .env.example).

  displacer logs api --tail 50
  displacer logs -f
  displacer logs --all --json -f`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if len(args) == 1 && (follow || all || asJSON) {
				return errors.New("-f, --all and --json are for displacer's events, not a service's logs; leave out SERVICE")
			}
			if all && name != "" {
				return errors.New("--all shows every project; leave out --project")
			}
			cl, err := e.runningClient()
			if err != nil {
				return err
			}
			if name == "" && !all {
				if name, err = cl.ResolveProject(ctx, "."); err != nil {
					return err
				}
			}
			if len(args) == 1 {
				out, err := cl.Logs(ctx, name, args[0], tail)
				fmt.Print(out)
				return err
			}
			show := eventPrinter(name == "", asJSON)
			if follow {
				return followEvents(ctx, cl, name, show)
			}
			evs, err := cl.RecentEvents(ctx, name)
			if err != nil {
				return err
			}
			if tail > 0 && len(evs) > tail {
				evs = evs[len(evs)-tail:]
			}
			for _, ev := range evs {
				show(ev)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "project", "", "project ID (default: the project in this directory)")
	cmd.Flags().IntVar(&tail, "tail", 200, "number of lines to show")
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "keep printing events as they happen")
	cmd.Flags().BoolVar(&all, "all", false, "show every project's events")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print events as JSON lines")
	return cmd
}

// eventPrinter prints one event a line: as JSON, or as a time and message,
// with the project in brackets when events of every project are shown.
func eventPrinter(everyProject, asJSON bool) func(controller.Event) {
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		return func(ev controller.Event) { _ = enc.Encode(ev) }
	}
	return func(ev controller.Event) {
		p := ""
		if everyProject && ev.Project != "" {
			p = "[" + ev.Project + "] "
		}
		fmt.Printf("%s %s%s\n", ev.Time.Local().Format("15:04:05"), p, ev.Message)
	}
}

// followEvents prints the event stream until interrupted: one project's,
// or every project's when project is "". Being interrupted isn't an error.
func followEvents(ctx context.Context, cl *daemon.Client, project string, show func(controller.Event)) error {
	err := cl.Events(ctx, project, nil, show)
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func newDownCmd(e *env) *cobra.Command {
	return projectCmd(e, &cobra.Command{
		Use:   "down",
		Short: "Stop the project",
		Long: `Stop the project: remove its containers and proxies on every node and
close its localhost ports. Volumes are kept, and so are the placements, so
displacer up brings it back where it was. Stop a base's worktrees first.

  displacer down
  displacer down --project ID`,
		Args: cobra.NoArgs,
	}, func(ctx context.Context, cl *daemon.Client, project string, _ []string) error {
		if err := cl.Down(ctx, project); err != nil {
			return err
		}
		fmt.Printf("project %s is down\n", project)
		return nil
	})
}
