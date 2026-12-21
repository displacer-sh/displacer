package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"displacer.sh/displacer/internal/controller"
)

// exitStatus ends the program with a command's own exit status, printing
// nothing: displacer run passes on the status of what it ran.
type exitStatus int

func (e exitStatus) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

func newRunCmd(e *env) *cobra.Command {
	var name, dir string
	var envs []string
	var tty bool
	cmd := &cobra.Command{
		Use:   "run [FLAGS] SERVICE COMMAND [ARG...]",
		Short: "Run a command in a service, wherever it runs",
		Long: `Run a command in a service's running container, on this machine or on
the server it was moved to, and print its output as it comes. displacer run
ends with the command's own exit status, so it works in scripts and for
coding agents. A sleeping service is woken first. In a worktree, a service
it hasn't forked runs the command in the base's container.

displacer run's own flags go before SERVICE: everything after it is the
command, flags included. A test suite run in a container that's already up
skips a new container's start.

On a terminal the command gets one too, for colours. Without one
(--tty=false, or output to a pipe or file), stdout and stderr stay apart.
Ctrl-C stops the command and whatever it started.

  displacer run api go test ./...
  displacer run -w /app/web web npm test -- --watch=false
  displacer run -e PGUSER=postgres db psql -c 'select 1'`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			req := controller.RunRequest{Service: args[0], Cmd: args[1:], Env: envs, Dir: dir, TTY: tty}
			if tty {
				req.Cols, req.Rows, _ = term.GetSize(int(os.Stdout.Fd()))
			}
			code, err := cl.Run(ctx, name, req, os.Stdout, os.Stderr)
			if err != nil {
				if ctx.Err() != nil {
					return exitStatus(130)
				}
				return err
			}
			if code != 0 {
				return exitStatus(code)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.SetInterspersed(false)
	f.StringVar(&name, "project", "", "project ID (default: the project in this directory)")
	f.StringArrayVarP(&envs, "env", "e", nil, "set an environment variable for the command (KEY=VALUE); repeat for more")
	f.StringVarP(&dir, "workdir", "w", "", "the directory in the container to run in (default: the container's own)")
	f.BoolVarP(&tty, "tty", "t", onTerminal(), "run on a terminal (default: when stdout is one)")
	return cmd
}

// onTerminal is whether stdout is a terminal.
func onTerminal() bool { return term.IsTerminal(int(os.Stdout.Fd())) }

// statusOf is the exit status err asks for: a command's own (exitStatus),
// or 0 when err isn't one.
func statusOf(err error) (int, bool) {
	var s exitStatus
	if errors.As(err, &s) {
		return int(s), true
	}
	return 0, false
}
