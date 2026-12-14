package agentsetup

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// OtherProjectError is Apply's refusal to repoint a repository whose agents
// are already set up for another of its compose projects. A repository has
// one displacer server per agent, so setting up a second project would take
// the first one's agents away from it.
type OtherProjectError struct {
	Have string // the project the agents use, relative to the root ("." is the root)
	Want string // the project asked for
}

// Error says which project the agents are set up for and which was asked
// for.
func (e *OtherProjectError) Error() string {
	return fmt.Sprintf("coding agents here are set up for %s, not %s", Place(e.Have), Place(e.Want))
}

// Place names a project directory relative to the root for people.
func Place(rel string) string {
	if rel == "." {
		return "the project at the repository's top"
	}
	return filepath.ToSlash(rel) + "/"
}

// Pinned is the project directory (relative to root, "." for the root) the
// repository's agents already run displacer's MCP server for, read from
// the first agent config that has the server. It's false when none does.
// A config that can't be read or parsed counts as not having the server.
func Pinned(root string) (rel string, ok bool) {
	read := func(p string) []byte {
		b, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		return b
	}
	for _, f := range []string{".mcp.json", ".gemini/settings.json", ".cursor/mcp.json"} {
		if args, ok := jsonServerArgs(read(f)); ok {
			return projectOf(args), true
		}
	}
	var doc codexServers
	if b := read(".codex/config.toml"); len(b) > 0 && toml.Unmarshal(b, &doc) == nil {
		if s, ok := doc.MCPServers["displacer"]; ok {
			return projectOf(s.Args), true
		}
	}
	return "", false
}

// jsonServerArgs is mcpServers.displacer.args in an agent's JSON config.
func jsonServerArgs(b []byte) ([]string, bool) {
	var doc struct {
		MCPServers map[string]struct {
			Args []string `json:"args"`
		} `json:"mcpServers"`
	}
	if len(b) == 0 || json.Unmarshal(b, &doc) != nil {
		return nil, false
	}
	s, ok := doc.MCPServers["displacer"]
	return s.Args, ok
}

// projectOf is the --project in a server's args, relative to the root:
// "." when there is none, with Cursor's ${workspaceFolder} taken off.
func projectOf(args []string) string {
	for i, a := range args {
		if a == "--project" && i+1 < len(args) {
			p := strings.TrimPrefix(strings.TrimPrefix(args[i+1], "${workspaceFolder}"), "/")
			if p == "" {
				return "."
			}
			return filepath.Clean(filepath.FromSlash(p))
		}
	}
	return "."
}

// checkPinned refuses to repoint a repository set up for another project.
func checkPinned(root, rel string, replace bool) error {
	have, ok := Pinned(root)
	if !ok || replace || filepath.Clean(have) == filepath.Clean(rel) {
		return nil
	}
	return &OtherProjectError{Have: have, Want: rel}
}

// IsOtherProject reports whether err is, or wraps, an [OtherProjectError],
// and returns it if so.
func IsOtherProject(err error) (*OtherProjectError, bool) {
	var e *OtherProjectError
	return e, errors.As(err, &e)
}
