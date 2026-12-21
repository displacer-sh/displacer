package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/version"
)

// helpGroup is a heading in `displacer --help` and the commands under it.
type helpGroup struct {
	title string
	cmds  []*cobra.Command
}

// plumbing is the group cobra's own help and completion commands join.
const plumbing = "Plumbing:"

// Run is the whole open core program. It runs the command args name and
// returns the process exit code: 0, 1 after an error, [ExitRestart], or
// the status of the command displacer run ran.
func Run(args []string) int { return RunWith(args, Extension{}) }

// Command is the root command with x's commands added, as [RunWith] runs
// it. It's for a build's tests, which check the tree it makes.
func Command(x Extension) *cobra.Command { return newRootCmd(x) }

// RunWith is [Run] with x's commands, daemon routes and hub RPCs added.
// Ctrl-C or SIGTERM cancels the running command's context. A failed
// command's error is printed to stderr, unless it's [ErrSilent]. An agent
// that ends to restart into another build has already logged why, and
// exits with [ExitRestart].
func RunWith(args []string, x Extension) int {
	ctx, stop := signalContext()
	defer stop()
	root := newRootCmd(x)
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		if errors.Is(err, errRestart) {
			return ExitRestart
		}
		if code, ok := statusOf(err); ok {
			return code
		}
		if !errors.Is(err, errSilent) {
			fmt.Fprintln(os.Stderr, "displacer:", err)
		}
		return 1
	}
	return 0
}

// errSilent fails a command whose output already said why.
var errSilent = errors.New("failed")

// newRootCmd is the root command: the open core's commands in their help
// groups, then x's. A failed command prints its error and not its usage,
// and RunWith prints that error rather than cobra. Cobra's own help and
// completion commands join the plumbing group, reworded to match the rest.
func newRootCmd(x Extension) *cobra.Command {
	e := &env{ext: x}
	var envFile string
	root := &cobra.Command{
		Use:   "displacer",
		Short: "Run compose services on this machine or on your servers",
		Long: `displacer runs a Docker Compose project's services on this machine or on
your team's machines. A service keeps its name and ports when it moves.

  displacer up                start the project in this directory
  displacer shift db devbox   move db to the server named devbox
  displacer ps                see where each service runs

Settings come from DISPLACER_* environment variables, then from the env file
named by --env-file or $DISPLACER_ENV_FILE, else <config dir>/.env.`,
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			return e.bootstrap(envFile)
		},
	}
	root.PersistentFlags().StringVar(&envFile, "env-file", "", "env file to read settings from")
	groups := []helpGroup{
		{"Everyday:", []*cobra.Command{newUpCmd(e), newDownCmd(e), newPsCmd(e), newLogsCmd(e), newRunCmd(e), newPortCmd(e)}},
		{"Moving services:", []*cobra.Command{newShiftCmd(e), newSyncCmd(e), newOfflineCmd(e), newOnlineCmd(e)}},
		{"Worktrees:", []*cobra.Command{newForkCmd(e), newUnforkCmd(e)}},
		{GroupTeam, []*cobra.Command{newTeamCmd(e), newMachineCmd(e), newEnvCmd(e), newRegistryCmd(e)}},
		{"Coding agents:", []*cobra.Command{newNeedCmd(e), newDoneCmd(e), newMCPCmd(e)}},
		{"Setup:", []*cobra.Command{newInitCmd(e), newRoleCmd(e), newDoctorCmd(e)}},
		{GroupServer, []*cobra.Command{newAgentCmd(e), newHubCmd(e)}},
		{plumbing, []*cobra.Command{newDaemonCmd(e), newVersionCmd(), newUIDemoCmd(e)}},
	}
	cobra.EnableCommandSorting = false // a cobra global: help lists commands in the order added, the most used first
	for _, g := range groups {
		root.AddGroup(&cobra.Group{ID: g.title, Title: g.title})
		for _, c := range g.cmds {
			c.GroupID = g.title
			root.AddCommand(c)
		}
	}
	if x.Commands != nil {
		x.Commands(&Host{e: e}, root)
	}
	root.SetHelpCommandGroupID(plumbing)
	root.SetCompletionCommandGroupID(plumbing)
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, c := range root.Commands() {
		switch c.Name() {
		case "help":
			c.Short = "Show help for a command"
		case "completion":
			c.Short = "Print a shell completion script"
		}
	}
	return root
}

// newVersionCmd is `displacer version`. It needs no settings, so its own
// empty PersistentPreRun stands in for the root's bootstrap: a bad env
// file doesn't keep it from printing the version.
func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			cmd.Println("displacer", version.String())
		},
		PersistentPreRun: func(*cobra.Command, []string) {},
	}
}
