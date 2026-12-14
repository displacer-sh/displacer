package agentsetup

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// codexTable is the header of displacer's server in .codex/config.toml.
const codexTable = "[mcp_servers.displacer]"

// codexServers is the part of .codex/config.toml read to compare.
type codexServers struct {
	MCPServers map[string]struct {
		Command string   `toml:"command"`
		Args    []string `toml:"args"`
	} `toml:"mcp_servers"`
}

// codexConfig adds (or updates) [mcp_servers.displacer] in Codex's project
// config. It edits the text rather than re-encoding it, so comments, order
// and the table's other keys (env, timeouts) stay as they are.
func codexConfig(old []byte, rel string) ([]byte, error) {
	args := append([]string{"mcp"}, projectArgs(rel)...)
	var doc codexServers
	if err := toml.Unmarshal(old, &doc); err != nil {
		return nil, fmt.Errorf("not TOML: %w", err)
	}
	cur, had := doc.MCPServers["displacer"]
	if had && cur.Command == "displacer" && slices.Equal(cur.Args, args) {
		return old, nil
	}
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = strconv.Quote(a)
	}
	body := "command = \"displacer\"\nargs = [" + strings.Join(quoted, ", ") + "]\n"
	lines := strings.SplitAfter(string(old), "\n")
	start := slices.IndexFunc(lines, func(l string) bool { return header(l) == codexTable })
	var out string
	switch {
	case start >= 0:
		end := start + 1
		for end < len(lines) && header(lines[end]) == "" {
			end++
		}
		var keep []string
		for _, l := range lines[start+1 : end] {
			if k := tomlKey(l); k != "command" && k != "args" {
				keep = append(keep, l)
			}
		}
		head := strings.Join(lines[:start+1], "")
		if !strings.HasSuffix(head, "\n") {
			head += "\n"
		}
		out = head + body + strings.Join(keep, "") + strings.Join(lines[end:], "")
	case had:
		return nil, errors.New("mcp_servers.displacer is set without its own [mcp_servers.displacer] table; edit it by hand")
	default:
		out = string(old)
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		if out != "" {
			out += "\n"
		}
		out += codexTable + "\n" + body
	}
	var check codexServers
	if err := toml.Unmarshal([]byte(out), &check); err != nil || !slices.Equal(check.MCPServers["displacer"].Args, args) {
		return nil, errors.New("couldn't update [mcp_servers.displacer]; edit it by hand")
	}
	return []byte(out), nil
}

// header is a TOML table header line with spaces, quotes and any comment
// taken out ("[a.b]"), or "" for any other line.
func header(line string) string {
	l := strings.TrimSpace(line)
	if !strings.HasPrefix(l, "[") {
		return ""
	}
	if i := strings.Index(l, "#"); i >= 0 {
		l = strings.TrimSpace(l[:i])
	}
	return strings.NewReplacer(" ", "", "\t", "", `"`, "", "'", "").Replace(l)
}

// tomlKey is the key a "key = value" line sets, or "".
func tomlKey(line string) string {
	k, _, ok := strings.Cut(line, "=")
	if !ok {
		return ""
	}
	return strings.Trim(strings.TrimSpace(k), `"'`)
}
