package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/agentsetup"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/mcp"
	"displacer.sh/displacer/internal/version"
)

// newMCPCmd is `displacer mcp`, the MCP server coding agents run, and its
// brief subcommand.
func newMCPCmd(e *env) *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve displacer's tools to a coding agent",
		Long: `Serve displacer's MCP tools to a coding agent over stdio. The tools act on
the project --project names, through the daemon. displacer init adds this
server to each coding agent's project config (.mcp.json, .codex/config.toml,
.cursor/mcp.json, .gemini/settings.json). To add it by hand, for example:

  claude mcp add displacer -- displacer mcp --project /path/to/project
  codex mcp add displacer -- displacer mcp --project /path/to/project`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return mcp.Serve(cmd.Context(), e.client(), os.Stdin, os.Stdout, dir, version.Version)
		},
	}
	cmd.Flags().StringVar(&dir, "project", ".", "a directory in the project")
	cmd.AddCommand(newBriefCmd(e))
	return cmd
}

// newBriefCmd is `displacer mcp brief`, the coding agents' session-start
// hook (agentsetup): a few lines on where this checkout's services run and
// what is advised, in the form the agent named by --agent reads. It never
// fails an agent's start: with no daemon or no running project it says
// nothing and exits 0.
func newBriefCmd(e *env) *cobra.Command {
	var dir, agent string
	cmd := &cobra.Command{
		Use:   "brief",
		Short: "Summarize the project for a coding agent",
		Long: `Print a summary of the project for a coding agent. The session-start
hooks that displacer init writes run this. --agent picks the output:
plain text for claude and codex, the agent's hook JSON for cursor, gemini
and copilot. It prints nothing (or {}) when the daemon isn't running.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			a, err := agentsetup.ParseAgent(agent)
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
			defer cancel()
			dir := instance.InCheckout(dir, hookCWD(os.Stdin))
			_, err = os.Stdout.Write(agentsetup.HookOutput(a, brief(ctx, e, dir)))
			return err
		},
	}
	cmd.Flags().StringVar(&dir, "project", ".", "a directory in the project")
	cmd.Flags().StringVar(&agent, "agent", string(agentsetup.Claude), "the agent reading it: claude, codex, cursor, gemini or copilot")
	return cmd
}

// hookCWD is the directory the session works in, from the JSON coding agents
// give a hook on stdin, or "" when there is none. The variable an agent sets
// for its project directory can name the main checkout while the session
// works in a worktree. A terminal is never read, and an agent that leaves
// stdin open without writing is given up on.
func hookCWD(in *os.File) string {
	fi, err := in.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
		return ""
	}
	got := make(chan string, 1)
	go func() { // ends with the input, or with this short-lived process
		var v struct {
			CWD string `json:"cwd"`
		}
		_ = json.NewDecoder(io.LimitReader(in, 1<<20)).Decode(&v)
		got <- v.CWD
	}()
	select {
	case cwd := <-got:
		return cwd
	case <-time.After(hookInputWait):
		return ""
	}
}

// hookInputWait bounds reading a hook's input, and briefWait waiting for
// the overlay of a worktree made moments ago. Both fit in the command's
// five seconds.
const (
	hookInputWait = 500 * time.Millisecond
	briefWait     = 3500 * time.Millisecond
)

// brief is mcp.Brief for the project in dir, or "" when there is none to
// give. In a worktree whose overlay isn't running it says so, since the
// base's brief would send the agent to the services everyone shares.
func brief(ctx context.Context, e *env, dir string) string {
	cl := e.client()
	if !cl.Running() {
		return ""
	}
	name, err := cl.AwaitProject(ctx, dir, briefWait)
	var we *daemon.WorktreeError
	if errors.As(err, &we) {
		return "displacer: " + we.Error() + "\n"
	}
	if err != nil {
		return ""
	}
	st, err := cl.Status(ctx, name)
	if err != nil {
		return ""
	}
	return mcp.Brief(st)
}

// agentFlags are init's flags that pick coding agents.
type agentFlags struct {
	each    map[agentsetup.Agent]*bool
	all     bool
	replace bool
}

// add declares the flags on cmd: one per agent, --all and --replace.
func (f *agentFlags) add(cmd *cobra.Command) {
	f.each = map[agentsetup.Agent]*bool{}
	for _, a := range agentsetup.All {
		f.each[a] = cmd.Flags().Bool(string(a), false, "set up "+a.Name())
	}
	cmd.Flags().BoolVar(&f.all, "all", false, "set up every coding agent displacer knows")
	cmd.Flags().BoolVar(&f.replace, "replace", false, "point agents set up for another project in this repository at this one")
}

// picked is the agents named by flag, nil when none were.
func (f *agentFlags) picked() []agentsetup.Agent {
	if f.all {
		return agentsetup.All
	}
	var out []agentsetup.Agent
	for _, a := range agentsetup.All {
		if *f.each[a] {
			out = append(out, a)
		}
	}
	return out
}

// setupAgents runs agentsetup for the project in dir, at its repository's
// top, for the agents named, or those the repository already uses, and
// says what it changed.
func setupAgents(ctx context.Context, dir string, agents []agentsetup.Agent, dry, replace bool) error {
	root, dir := resolved(gitTop(ctx, dir)), resolved(dir)
	detected, found := len(agents) == 0, len(agentsetup.Found(root)) > 0
	if detected {
		agents = agentsetup.Detect(root)
	}
	o := agentsetup.Options{Root: root, ProjectDir: dir, Agents: agents, DryRun: dry, Replace: replace}
	ch, err := agentsetup.Apply(o)
	if other, ok := agentsetup.IsOtherProject(err); ok {
		if o.Replace, err = mayReplace(other, dry); err != nil {
			return err
		}
		ch, err = agentsetup.Apply(o)
	}
	if err != nil {
		return err
	}
	if len(ch) == 0 {
		fmt.Printf("%s: already set up to use displacer here.\n", agentNames(agents))
		return nil
	}
	if detected {
		if !found {
			fmt.Printf("No coding agent's files are here, so this sets up %s.\n", agentNames(agents))
		} else {
			fmt.Printf("This repository has files for %s, so this sets those up.\n", agentNames(agents))
		}
		fmt.Println("Name the agents with --claude, --codex, --cursor, --gemini and --copilot, or use --all.")
	}
	verb := "Wrote"
	if dry {
		verb = "Would write"
	}
	for _, c := range ch {
		fmt.Printf("%s %s: %s\n", verb, c.Path, c.What)
	}
	if dry {
		return nil
	}
	fmt.Println("Commit them. Then:")
	for _, a := range agents {
		fmt.Println("  " + a.Next())
	}
	return nil
}

// mayReplace decides about agents set up for another project in the same
// repository. A dry run says so and goes on; otherwise it asks, and off a
// terminal it stops and names --replace.
func mayReplace(e *agentsetup.OtherProjectError, dry bool) (bool, error) {
	fmt.Printf("Coding agents in this repository are set up for %s.\n", agentsetup.Place(e.Have))
	fmt.Printf("A repository has one displacer server per agent, so setting up %s takes them off it.\n", agentsetup.Place(e.Want))
	switch {
	case dry:
		fmt.Println("With --replace, or a yes when asked, init would write:")
		return true, nil
	case !interactive():
		return false, errors.New("not replacing it: run again with --replace to point them at this project")
	case !confirm("Point them at " + agentsetup.Place(e.Want) + " instead?"):
		return false, errSilent
	}
	return true, nil
}

// agentNames is "Claude Code", "Claude Code and Codex", "A, B and C".
func agentNames(agents []agentsetup.Agent) string {
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = a.Name()
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// resolved is p with symlinks resolved, so the project is seen inside its
// repository however either was reached.
func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// gitTop is the top of dir's git checkout, or dir when it isn't in one.
func gitTop(ctx context.Context, dir string) string {
	out, err := runGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return dir
	}
	top := strings.TrimSpace(out)
	if _, err := os.Stat(top); err != nil {
		return dir
	}
	return top
}

// runGit runs git with args in dir and returns its stdout.
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	return string(out), err
}
