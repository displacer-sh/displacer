// Package agentsetup writes what a repository needs for coding agents to use
// displacer without anyone wiring it up by hand.
//
// For each agent it's asked for (Claude Code, Codex, Cursor, Gemini CLI,
// GitHub Copilot), [Apply] writes the agent's project MCP config, which runs
// `displacer mcp`, and a session-start hook that runs `displacer mcp brief`
// to put the instance's placements and advice in the agent's context. It
// also writes a short section in AGENTS.md, and in CLAUDE.md when the
// repository has one and Claude Code is among the agents.
//
// Every file is merged, never replaced. Other MCP servers, hooks and
// instructions stay as they are, and running it again changes nothing.
// [Check] runs the same plan without writing to report what's missing, and
// [Pinned] reads which of a repository's compose projects its agents are
// already set up for.
//
// The files: agents.go names the agents and detects them, steps.go says
// which file each agent needs, and mcpconfig.go, codex.go, hooks.go and
// notes.go make each kind of edit.
package agentsetup
