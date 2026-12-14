package agentsetup

// kind is which of an agent's needs a file meets, for Check.
type kind int

const (
	kindMCP kind = iota
	kindHook
	kindNotes
)

// step is one edit to one file.
type step struct {
	path, what string
	kind       kind
	edit       func([]byte) ([]byte, error)
}

const (
	whatMCP   = "the displacer MCP server"
	whatHook  = "a SessionStart hook running `displacer mcp brief`"
	whatNotes = "how this repository runs its services"
)

// stepsFor is what agent a needs in a repository whose compose project is
// at rel below the root.
func stepsFor(a Agent, rel string) []step {
	switch a {
	case Claude:
		return []step{
			{".mcp.json", whatMCP, kindMCP, func(b []byte) ([]byte, error) { return mcpJSON(b, rel) }},
			{".claude/settings.json", whatHook, kindHook, func(b []byte) ([]byte, error) { return nestedHook(b, a, rel) }},
		}
	case Codex:
		return []step{
			{".codex/config.toml", whatMCP, kindMCP, func(b []byte) ([]byte, error) { return codexConfig(b, rel) }},
			{".codex/hooks.json", whatHook, kindHook, func(b []byte) ([]byte, error) { return nestedHook(b, a, rel) }},
		}
	case Cursor:
		return []step{
			{".cursor/mcp.json", whatMCP, kindMCP, func(b []byte) ([]byte, error) { return cursorMCP(b, rel) }},
			{".cursor/hooks.json", whatHook, kindHook, func(b []byte) ([]byte, error) { return flatHook(b, a, rel) }},
		}
	case Gemini:
		return []step{
			{".gemini/settings.json", whatMCP, kindMCP, func(b []byte) ([]byte, error) { return geminiMCP(b, rel) }},
			{".gemini/settings.json", whatHook, kindHook, func(b []byte) ([]byte, error) { return nestedHook(b, a, rel) }},
			{".gemini/settings.json", "AGENTS.md as a context file", kindNotes, geminiContext},
		}
	case Copilot:
		return []step{
			{".mcp.json", whatMCP, kindMCP, func(b []byte) ([]byte, error) { return mcpJSON(b, rel) }},
			{".github/hooks/displacer.json", whatHook, kindHook, func(b []byte) ([]byte, error) { return flatHook(b, a, rel) }},
		}
	}
	return nil
}
