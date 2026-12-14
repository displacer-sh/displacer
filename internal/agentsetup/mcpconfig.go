package agentsetup

import (
	"errors"
	"path/filepath"
	"slices"
)

// errNotNames is geminiContext's error for a context.fileName it can't
// add to.
var errNotNames = errors.New("context.fileName is not a name or a list of names")

// mcpJSON adds (or updates) mcpServers.displacer in .mcp.json, the file
// Claude Code, Copilot CLI and VS Code's Copilot all read, keeping
// everything else. The project is relative: they start the server at the
// repository's top.
func mcpJSON(old []byte, rel string) ([]byte, error) {
	return setServer(old, "mcpServers", map[string]any{
		"type":    "stdio",
		"command": "displacer",
		"args":    append([]string{"mcp"}, projectArgs(rel)...),
	})
}

// cursorMCP is .cursor/mcp.json. Cursor resolves ${workspaceFolder} in
// args, so the project holds wherever the server is started.
func cursorMCP(old []byte, rel string) ([]byte, error) {
	dir := "${workspaceFolder}"
	if rel != "." {
		dir += "/" + filepath.ToSlash(rel)
	}
	return setServer(old, "mcpServers", map[string]any{
		"type":    "stdio",
		"command": "displacer",
		"args":    []string{"mcp", "--project", dir},
	})
}

// geminiMCP is mcpServers.displacer in .gemini/settings.json.
func geminiMCP(old []byte, rel string) ([]byte, error) {
	return setServer(old, "mcpServers", map[string]any{
		"command": "displacer",
		"args":    append([]string{"mcp"}, projectArgs(rel)...),
	})
}

// setServer sets doc[key].displacer to server, keeping other servers.
func setServer(old []byte, key string, server map[string]any) ([]byte, error) {
	doc, err := object(old)
	if err != nil {
		return nil, err
	}
	servers, err := child(doc, key)
	if err != nil {
		return nil, err
	}
	servers["displacer"] = server
	return encode(doc, old)
}

// geminiContext makes Gemini CLI read AGENTS.md (context.fileName), as
// well as GEMINI.md, which it reads by default, or the names already set.
func geminiContext(old []byte) ([]byte, error) {
	doc, err := object(old)
	if err != nil {
		return nil, err
	}
	ctx, err := child(doc, "context")
	if err != nil {
		return nil, err
	}
	var names []any
	switch v := ctx["fileName"].(type) {
	case nil:
		names = []any{"GEMINI.md"}
	case string:
		if v == "AGENTS.md" {
			return old, nil
		}
		names = []any{v}
	case []any:
		names = v
	default:
		return nil, errNotNames
	}
	if !slices.Contains(names, any("AGENTS.md")) {
		names = append([]any{"AGENTS.md"}, names...)
	}
	ctx["fileName"] = names
	return encode(doc, old)
}
