package agentsetup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Agent is a coding agent displacer can wire a repository for.
type Agent string

// The agents, in the order their files are written and named.
const (
	Claude  Agent = "claude"
	Codex   Agent = "codex"
	Cursor  Agent = "cursor"
	Gemini  Agent = "gemini"
	Copilot Agent = "copilot"
)

// All is every agent, in order.
var All = []Agent{Claude, Codex, Cursor, Gemini, Copilot}

// Name is the agent's product name.
func (a Agent) Name() string {
	switch a {
	case Claude:
		return "Claude Code"
	case Codex:
		return "Codex"
	case Cursor:
		return "Cursor"
	case Gemini:
		return "Gemini CLI"
	case Copilot:
		return "GitHub Copilot"
	}
	return string(a)
}

// Next says what the agent asks of someone before it uses the files.
func (a Agent) Next() string {
	switch a {
	case Claude:
		return "Claude Code asks once to allow the server."
	case Codex:
		return "Codex reads .codex/ only in a trusted project. Trust its hook in /hooks."
	case Cursor:
		return "Cursor asks before it runs a displacer tool."
	case Gemini:
		return "Gemini CLI reads .gemini/settings.json once you trust the folder."
	case Copilot:
		return "GitHub Copilot loads the server and the hook once you trust the folder."
	}
	return ""
}

// ParseAgent returns the agent a name (claude, codex, cursor, gemini,
// copilot) stands for, ignoring case.
func ParseAgent(s string) (Agent, error) {
	for _, a := range All {
		if strings.EqualFold(s, string(a)) {
			return a, nil
		}
	}
	return "", fmt.Errorf("unknown coding agent %q (want claude, codex, cursor, gemini or copilot)", s)
}

// signs are the files and directories that show a repository already uses
// an agent. .mcp.json and AGENTS.md are left out: several agents read them.
var signs = map[Agent][]string{
	Claude:  {".claude", "CLAUDE.md"},
	Codex:   {".codex"},
	Cursor:  {".cursor", ".cursorrules"},
	Gemini:  {".gemini", "GEMINI.md"},
	Copilot: {".github/copilot-instructions.md", ".github/instructions", ".github/hooks", ".github/mcp.json", ".vscode/mcp.json"},
}

// Detect is the agents the repository at root already has files for, in
// order, or Claude Code alone when it has none.
func Detect(root string) []Agent {
	if out := Found(root); len(out) > 0 {
		return out
	}
	return []Agent{Claude}
}

// Found is the agents the repository at root already has files for, in
// order.
func Found(root string) []Agent {
	var out []Agent
	for _, a := range All {
		for _, p := range signs[a] {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err == nil {
				out = append(out, a)
				break
			}
		}
	}
	return out
}
