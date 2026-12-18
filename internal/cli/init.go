package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/defaults"
)

// initOptions are `displacer init`'s flags.
type initOptions struct {
	file, remote                 string
	yes, agents, agentsOnly, dry bool
	which                        agentFlags
}

func newInitCmd(e *env) *cobra.Command {
	var o initOptions
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Set up a project's default placements and coding agents",
		Long: `Suggest a node for each service, let you change them, and write
.displacer.yaml next to the compose file. Commit it. It names roles such as
local, remote or gpu, not servers. Each person maps roles to their own
servers with displacer role.

init also writes the files coding agents need to use displacer: each
agent's MCP config running displacer mcp, a session-start hook running
displacer mcp brief, and a section in AGENTS.md. Commit those too.

  --claude   .mcp.json and a SessionStart hook in .claude/settings.json
  --codex    .codex/config.toml and .codex/hooks.json
  --cursor   .cursor/mcp.json and .cursor/hooks.json
  --gemini   .gemini/settings.json: the server, a hook, AGENTS.md as context
  --copilot  .mcp.json and .github/hooks/displacer.json

With none of these, init sets up the agents the repository already has
files for (.claude, .codex, .cursor, .gemini, Copilot's files in .github),
or Claude Code when it has none. --all sets up every one.

In a worktree, init writes the worktree's own .displacer.yaml.

A repository has one displacer MCP server per agent. If its agents are set
up for another compose project in it, init asks before pointing them at
this one. Off a terminal it needs --replace.

  displacer init
  displacer init --yes
  displacer init --agents-only --claude --codex
  displacer init --agents-only --all --dry-run`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runInit(cmd.Context(), e, o)
		},
	}
	o.which.add(cmd)
	f := cmd.Flags()
	f.StringVarP(&o.file, "file", "f", "", "compose file (default compose.yaml, compose.yml or docker-compose.yml)")
	f.StringVar(&o.remote, "remote", "", "the team machine that remote means")
	f.BoolVarP(&o.yes, "yes", "y", false, "save the suggestions without asking")
	f.BoolVar(&o.agents, "agents", true, "also set up coding agents")
	f.BoolVar(&o.agentsOnly, "agents-only", false, "only set up coding agents")
	f.BoolVar(&o.dry, "dry-run", false, "with --agents-only, print the changes without writing them")
	cmd.MarkFlagsMutuallyExclusive("agents-only", "yes")
	return cmd
}

// runInit writes the project's .displacer.yaml, from the walkthrough or,
// with --yes, from the suggestions as they are. Then it says how to move
// running services to the new defaults, and sets up coding agents.
func runInit(ctx context.Context, e *env, o initOptions) error {
	ident, proj, baseDir, err := checkout(o.file)
	if err != nil {
		return err
	}
	if o.agentsOnly {
		return setupAgents(ctx, proj.Dir, o.which.picked(), o.dry, o.which.replace)
	}
	if o.dry {
		return errors.New("--dry-run goes with --agents-only")
	}
	warnUnkept(proj)
	p, err := e.newPlan(ctx, proj, baseDir, o.remote)
	if err != nil {
		return err
	}
	switch {
	case o.yes:
		if err := p.print(); err != nil {
			return err
		}
		if err := p.save(); err != nil {
			return err
		}
		fmt.Printf("Wrote %s; commit it so teammates start from the same defaults.\n", defaults.FileName)
	case !interactive():
		return errNotInteractive
	default:
		if err := p.walkthrough(); err != nil {
			return err
		}
	}
	warnHostNetwork(p)
	if st := e.runningStatus(ctx, ident.ID(), proj.File); st != nil {
		printMoves(p, *st)
	}
	if o.agents {
		fmt.Println()
		return setupAgents(ctx, proj.Dir, o.which.picked(), false, o.which.replace)
	}
	return nil
}

// runningStatus is the instance's status if the daemon runs it from that
// compose file, else nil.
func (e *env) runningStatus(ctx context.Context, id, file string) *controller.Status {
	cl := e.client()
	if !cl.Running() {
		return nil
	}
	st, err := cl.Status(ctx, id)
	if err != nil || st.ComposeFile != file {
		return nil
	}
	return &st
}

// printMoves says how to move running services to their new defaults:
// saved placements win over the file, so nothing moves by itself. In a
// worktree only its forks count: the rest are the base's.
func printMoves(p *placementPlan, st controller.Status) {
	first := true
	for _, s := range st.Services {
		if st.Base != "" && !s.Forked || s.NetworkMode == compose.NetworkHost { // it moves only when shifted
			continue
		}
		node := p.nodeOf(p.suggest[s.Service].Placement, st.LocalNode)
		if node == "" || node == s.Placement {
			continue
		}
		if first {
			fmt.Println("Running services keep their placement; to move them to the new defaults:")
			first = false
		}
		fmt.Printf("  displacer shift %s %s\n", s.Service, node)
	}
}

// nodeOf is the node a placement as written means here, "" if none.
func (p *placementPlan) nodeOf(pl, local string) string {
	switch pl {
	case defaults.Local:
		return local
	case defaults.Remote:
		return p.remote
	}
	if a, ok := p.roles[pl]; ok {
		return a
	}
	for _, a := range p.agents {
		if a == pl {
			return a
		}
	}
	return ""
}
