package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

func newSyncCmd(e *env) *cobra.Command {
	var all, prune, dryRun bool
	cmd := projectCmd(e, &cobra.Command{
		Use:   "sync [ID...|--all]",
		Short: "Apply displacer's advice",
		Long: `Apply displacer's advice. In a worktree, with no IDs, fork the services the
worktree changed and the services that call them, and rebuild forks whose
code changed. In the base, with no IDs, list the advice and its IDs.

With IDs from displacer ps, or --all, apply those advice items. Advice covers
worktree changes, data stores on this machine, services marked prefer: remote
and memory pressure. It skips services marked with displacer need.

--prune drops the databases of worktrees that no longer exist.

  displacer sync
  displacer sync shift:db:devbox
  displacer sync --prune --dry-run`,
	}, func(ctx context.Context, cl *daemon.Client, project string, args []string) error {
		switch {
		case prune:
			if len(args) > 0 || all {
				return errors.New("--prune takes no IDs")
			}
			return pruneDatabases(ctx, cl, project, dryRun)
		case dryRun:
			return errors.New("--dry-run goes with --prune")
		case all:
			return applyAdvice(ctx, cl, project, []string{"all"})
		case len(args) > 0:
			return applyAdvice(ctx, cl, project, args)
		}
		st, err := cl.Status(ctx, project)
		if err != nil {
			return err
		}
		if st.Base == "" {
			return listAdvice(st.Advice)
		}
		return syncWorktree(ctx, cl, project)
	})
	cmd.Flags().BoolVar(&all, "all", false, "apply every advice item")
	cmd.Flags().BoolVar(&prune, "prune", false, "drop the databases of deleted worktrees")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "with --prune, list the databases without dropping them")
	return cmd
}

// syncWorktree forks what the worktree changed and redeploys forks whose
// code changed.
func syncWorktree(ctx context.Context, cl *daemon.Client, project string) error {
	fmt.Printf("syncing %s…\n", project)
	r, err := cl.Sync(ctx, project)
	if err != nil {
		return err
	}
	if len(r.Forked) > 0 {
		fmt.Printf("forked: %s\n", strings.Join(r.Forked, ", "))
	}
	if len(r.Redeployed) > 0 {
		fmt.Printf("redeployed: %s\n", strings.Join(r.Redeployed, ", "))
	}
	if r.Duration != "" {
		fmt.Printf("done in %s\n", r.Duration)
	}
	printNotes(r.Notes)
	return nil
}

// listAdvice prints the advice items and how to apply them.
func listAdvice(items []controller.AdviceItem) error {
	if len(items) == 0 {
		fmt.Println("nothing to advise: every service is where it should be")
		return nil
	}
	fmt.Print(controller.AdviceSummary(items))
	fmt.Println("\nrun `displacer sync ID...` (or --all) to do it")
	return nil
}

// applyAdvice applies the advice items ids names ("all" for every one)
// and fails if any of them did.
func applyAdvice(ctx context.Context, cl *daemon.Client, project string, ids []string) error {
	res, err := cl.Apply(ctx, project, ids)
	if err != nil {
		return err
	}
	for _, d := range res.Done {
		fmt.Println("done:", d)
	}
	for _, f := range res.Failed {
		fmt.Println("failed:", f)
	}
	for _, n := range res.Notes {
		fmt.Println("note:", n)
	}
	if len(res.Failed) > 0 {
		return errors.New("some advice failed")
	}
	return nil
}

// pruneDatabases drops the databases of worktrees that no longer exist,
// or with dryRun lists them.
func pruneDatabases(ctx context.Context, cl *daemon.Client, project string, dryRun bool) error {
	res, err := cl.PruneDatabases(ctx, project, dryRun)
	for _, p := range res {
		verb := "dropped"
		if !p.Dropped {
			verb = "would drop"
		}
		fmt.Printf("%s: %s %s\n", p.Service, verb, p.Name)
	}
	if err == nil && len(res) == 0 {
		fmt.Println("no worktree databases to drop")
	}
	return err
}
