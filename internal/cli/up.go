package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/instance"
)

// upOptions are `displacer up`'s flags.
type upOptions struct {
	file   string
	remote string
	reset  bool
	quiet  bool
	yes    bool
}

func newUpCmd(e *env) *cobra.Command {
	var o upOptions
	cmd := &cobra.Command{
		Use:   "up",
		Short: "Start the project in this directory",
		Long: `Start the project whose compose file is in this directory, and the daemon
if it isn't running. In a git worktree, start the worktree's overlay. The
base must be up first.

Services start where you last placed them, else where .displacer.yaml says.
Without that file, up suggests a node for each service and asks before
saving it.

On a project that's already up, up reads the compose file and
.displacer.yaml again and restarts only the services that changed.

  displacer up
  displacer up -f compose.dev.yaml --remote devbox`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runUp(cmd.Context(), e, o)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&o.file, "file", "f", "", "compose file (default compose.yaml, compose.yml or docker-compose.yml)")
	f.StringVar(&o.remote, "remote", "", "the team machine that remote means")
	f.BoolVar(&o.reset, "reset", false, "forget saved placements and start from the defaults")
	f.BoolVarP(&o.quiet, "quiet", "q", false, "don't print progress")
	f.BoolVarP(&o.yes, "yes", "y", false, "use the suggested placements without asking or saving them")
	return cmd
}

// runUp starts the project through the daemon, starting the daemon first if
// needed, and streams its progress. It loads the compose file here too, to
// report a bad one before the daemon starts and to learn the instance's ID
// for the event stream. It goes on without progress if the stream fails.
func runUp(ctx context.Context, e *env, o upOptions) error {
	var err error
	if o.file == "" {
		if o.file, err = compose.FindFile("."); err != nil {
			return err
		}
	}
	ident, proj, err := instance.Resolve(o.file)
	if err != nil {
		return err
	}
	if !ident.IsOverlay() {
		warnUnkept(proj)
	}
	if o.quiet { // otherwise the daemon's events say them
		for _, w := range proj.Warnings() {
			fmt.Fprintln(os.Stderr, "warning: "+w)
		}
	}
	if firstUp(ident.IsOverlay(), proj.Dir, o.reset) && !o.yes && interactive() {
		p, err := e.newPlan(ctx, proj, proj.Dir, o.remote)
		if err != nil {
			return err
		}
		if err := p.walkthrough(); err != nil {
			return err
		}
	}
	cl := e.client()
	if err := cl.Ensure(e.cfg, e.envFile); err != nil {
		return err
	}

	evCtx, stopEvents := context.WithCancel(ctx)
	defer stopEvents()
	ready := make(chan struct{})
	done := make(chan struct{})
	if o.quiet {
		close(ready)
		close(done)
	} else {
		go func() {
			defer close(done)
			_ = cl.Events(evCtx, ident.ID(), ready, func(ev controller.Event) {
				fmt.Printf("%s %s\n", ev.Time.Format("15:04:05"), ev.Message)
			})
		}()
	}
	select {
	case <-ready:
	case <-done: // the stream failed before it was ready; go on without it
	}
	st, err := cl.Up(ctx, proj.File, o.remote, o.reset)
	stopEvents()
	<-done
	if err != nil {
		return err
	}
	fmt.Println()
	printStatus(st)
	return nil
}

// firstUp reports whether up should offer the walkthrough: for a base
// project with no .displacer.yaml, and either no saved placements or
// --reset.
// A .displacer.yaml that doesn't load doesn't count: the daemon reports it.
func firstUp(overlay bool, dir string, reset bool) bool {
	if overlay {
		return false
	}
	if f, err := defaults.Load(dir); f != nil || err != nil {
		return false
	}
	return reset || !defaults.HasState(dir)
}
