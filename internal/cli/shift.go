package cli

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

func newShiftCmd(e *env) *cobra.Command {
	var fresh, keepAside, save bool
	cmd := projectCmd(e, &cobra.Command{
		Use:   "shift SERVICE NODE",
		Short: "Move a service to another node",
		Long: `Move a service to NODE: local for this machine, remote for the project's
default server, or a team machine's name. Its name and ports don't change.
Placing a service where it already runs rebuilds it.

Named volumes move with the service, and callers wait while the data copies.
Use --fresh to skip the copy and use the volumes already on NODE. If NODE
has data of its own in them, the move stops; --keep-aside moves anyway and
keeps that data under a dated name.

The placement is saved in .displacer/ and isn't committed. Use --save to also
write it to .displacer.yaml.

In a worktree, shift moves forks. Use displacer fork to make one.

  displacer shift db devbox
  displacer shift api local --save`,
		Args: cobra.ExactArgs(2),
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		return placeService(ctx, cl, project, args[0], args[1], controller.PlaceOptions{Fresh: fresh, KeepAside: keepAside}, save)
	})
	cmd.Flags().BoolVar(&fresh, "fresh", false, "don't copy volumes; use the ones on NODE")
	cmd.Flags().BoolVar(&keepAside, "keep-aside", false, "if NODE has data of its own in the volumes, keep it under a dated name and copy over it")
	cmd.Flags().BoolVar(&save, "save", false, "also write the placement to .displacer.yaml")
	return cmd
}

func newForkCmd(e *env) *cobra.Command {
	var save bool
	cmd := projectCmd(e, &cobra.Command{
		Use:   "fork SERVICE [NODE]",
		Short: "Run a worktree's own copy of a service",
		Long: `In a worktree, run a copy of SERVICE built from the worktree's code. The
worktree's services call the fork. The base and other worktrees don't.

Without NODE, the fork goes where the worktree's .displacer.yaml says, else on
the remote server. A service that bind-mounts host paths stays on this
machine.

  displacer fork api
  displacer fork worker local --save`,
		Args: cobra.RangeArgs(1, 2),
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		where := ""
		if len(args) == 2 {
			where = args[1]
		}
		return fork(ctx, cl, project, args[0], where, save)
	})
	cmd.Flags().BoolVar(&save, "save", false, "also write NODE to the worktree's .displacer.yaml")
	return cmd
}

func newUnforkCmd(e *env) *cobra.Command {
	cmd := projectCmd(e, &cobra.Command{
		Use:   "unfork SERVICE",
		Short: "Go back to the base's copy of a service",
		Long: `In a worktree, remove the fork of SERVICE and use the base's copy again.
sync won't fork it again until you run displacer fork.

  displacer unfork worker`,
		Args: cobra.ExactArgs(1),
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		return unfork(ctx, cl, project, args[0])
	})
	return cmd
}

func newNeedCmd(e *env) *cobra.Command {
	cmd := projectCmd(e, &cobra.Command{
		Use:   "need SERVICE edit|debug|loadtest",
		Short: "Place a service for a task",
		Long: `Say what you're about to do with a service and displacer places it:

  edit, debug   run it on this machine, built from this checkout
  loadtest      move it off this machine, to a server of its own if it
                uses the team's

In a worktree, edit and debug fork the service. Run displacer done when
you're finished. Until then, advice leaves the service alone. Coding agents
use the MCP tools displacer_need and displacer_done.

  displacer need api edit
  displacer done api`,
		Args: cobra.ExactArgs(2),
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		return need(ctx, cl, project, args[0], args[1])
	})
	return cmd
}

func newDoneCmd(e *env) *cobra.Command {
	cmd := projectCmd(e, &cobra.Command{
		Use:   "done SERVICE",
		Short: "Put a service back after need",
		Long: `Say you're finished with what displacer need placed a service for. displacer
puts it back where it was and advice covers it again.

  displacer done api`,
		Args: cobra.ExactArgs(1),
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		return need(ctx, cl, project, args[0], "done")
	})
	return cmd
}

// placeService moves svc to where, or gives it its own server or puts it
// back on the team's as opts says, and prints what moved and how long
// callers waited. With save, it also writes the placement to
// .displacer.yaml.
func placeService(ctx context.Context, cl *daemon.Client, project, svc, where string, opts controller.PlaceOptions, save bool) error {
	t0 := time.Now()
	switch {
	case opts.Own:
		fmt.Printf("giving %s a server of your own…\n", svc)
	case opts.Shared:
		fmt.Printf("putting %s back on the team's server…\n", svc)
	default:
		fmt.Printf("placing %s on %s…\n", svc, where)
	}
	r, err := cl.PlaceWith(ctx, project, svc, where, opts)
	if err != nil {
		return err
	}
	fmt.Printf("%s: %s → %s in %s\n", r.Service, r.From, r.To, time.Since(t0).Round(time.Millisecond))
	if r.Paused != "" && r.Copied == 0 { // nothing to copy: a host-networked service pauses anyway
		fmt.Printf("callers waited %s\n", r.Paused)
	} else if r.Paused != "" {
		fmt.Printf("moved %s of volume data; callers waited %s\n", controller.HumanBytes(r.Copied), r.Paused)
	}
	printNotes(r.Notes)
	if save {
		return saveDefault(ctx, cl, project, r.Service)
	}
	return nil
}

// fork forks svc in the worktree's project, on where or the default, and
// prints how to reach the fork. With save, it also writes the placement to
// the worktree's .displacer.yaml.
func fork(ctx context.Context, cl *daemon.Client, project, svc, where string, save bool) error {
	fmt.Printf("forking %s in %s…\n", svc, project)
	r, err := cl.Fork(ctx, project, svc, where)
	if err != nil {
		return err
	}
	fmt.Printf("%s: forked on %s in %s\n", r.Service, r.To, r.Duration)
	printNotes(r.Notes)
	if st, err := cl.Status(ctx, project); err == nil {
		for _, s := range st.Services {
			if s.Service == svc && len(s.Published) > 0 {
				fmt.Printf("reach it at %s\n", strings.Join(s.Published, ", "))
			}
			if s.Service == svc && s.URL != "" {
				fmt.Printf("http: %s\n", s.URL)
			}
		}
	}
	if save {
		return saveDefault(ctx, cl, project, svc)
	}
	return nil
}

// unfork removes the worktree's fork of svc.
func unfork(ctx context.Context, cl *daemon.Client, project, svc string) error {
	if err := cl.Unfork(ctx, project, svc); err != nil {
		return err
	}
	fmt.Printf("%s: unforked; %s now uses the base's\n", svc, project)
	return nil
}

// need places svc for intent (edit, debug, loadtest), or puts it back
// with "done", and prints what that did.
func need(ctx context.Context, cl *daemon.Client, project, svc, intent string) error {
	res, err := cl.Need(ctx, project, svc, intent)
	if err != nil {
		return err
	}
	for _, d := range res.Did {
		fmt.Println(d)
	}
	for _, n := range res.Notes {
		fmt.Println("note:", n)
	}
	return nil
}

// placeBase runs the project on your own base, with own, or goes back to
// the team's. empty starts your own base's databases empty.
func placeBase(ctx context.Context, cl *daemon.Client, project string, own, empty bool) error {
	note, err := cl.SetOwnBase(ctx, project, own, empty)
	if err != nil {
		return err
	}
	fmt.Println(note)
	return nil
}
