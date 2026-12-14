package agentsetup

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

// hookMarker is the part of our hook's command that finds it among
// others.
const hookMarker = "displacer mcp brief"

// hookCommand is the shell command an agent's session-start hook runs. It
// never fails the agent's start: without displacer on PATH, or without a
// daemon, it says nothing (an empty JSON object to agents that read JSON).
// The project is found from the variable the agent sets for its project
// directory, or from git where it sets none.
func hookCommand(a Agent, rel string) string {
	sub := ""
	if rel != "." {
		sub = "/" + filepath.ToSlash(rel)
	}
	dir := `"$(git rev-parse --show-toplevel)` + sub + `"`
	switch a {
	case Claude:
		dir = `"$CLAUDE_PROJECT_DIR` + sub + `"`
	case Cursor:
		dir = `"$CURSOR_PROJECT_DIR` + sub + `"`
	case Gemini:
		dir = `"$GEMINI_PROJECT_DIR` + sub + `"`
	}
	flag, otherwise := "", "true"
	if a != Claude {
		flag = " --agent " + string(a)
	}
	if hookReadsJSON(a) {
		otherwise = "echo '{}'"
	}
	return "command -v displacer >/dev/null 2>&1 && displacer mcp brief" + flag + " --project " + dir + " || " + otherwise
}

// hookReadsJSON is whether the agent parses its hook's stdout as JSON
// rather than taking plain text as context.
func hookReadsJSON(a Agent) bool { return a == Cursor || a == Gemini || a == Copilot }

// HookOutput is what `displacer mcp brief --agent a` prints for brief:
// plain text for Claude Code and Codex, which add stdout to the context,
// and each other agent's JSON for added context. An empty brief is
// nothing, or an empty JSON object.
func HookOutput(a Agent, brief string) []byte {
	if !hookReadsJSON(a) {
		return []byte(brief)
	}
	var v any = map[string]any{}
	if brief != "" {
		switch a {
		case Cursor:
			v = map[string]any{"additional_context": brief}
		case Gemini:
			v = map[string]any{"hookSpecificOutput": map[string]any{"hookEventName": "SessionStart", "additionalContext": brief}}
		case Copilot:
			v = map[string]any{"additionalContext": brief}
		}
	}
	b, _ := json.Marshal(v)
	return append(b, '\n')
}

// nestedHook adds the session-start hook in the form Claude Code, Codex
// and Gemini CLI share (hooks.SessionStart: groups, each with hooks), or
// brings ours up to date in place, since the project may have moved. Codex
// takes its timeout in seconds and Gemini CLI in milliseconds.
func nestedHook(old []byte, a Agent, rel string) ([]byte, error) {
	doc, err := object(old)
	if err != nil {
		return nil, err
	}
	hooks, err := child(doc, "hooks")
	if err != nil {
		return nil, err
	}
	groups, err := list(hooks, "SessionStart")
	if err != nil {
		return nil, err
	}
	hook := map[string]any{"type": "command", "command": hookCommand(a, rel)}
	switch a {
	case Codex:
		hook["timeout"] = 10
	case Gemini:
		hook["name"] = "displacer-brief"
		hook["timeout"] = 10000
	}
	for _, g := range groups {
		gm, _ := g.(map[string]any)
		hs, _ := gm["hooks"].([]any)
		if i := ours(hs); i >= 0 {
			hs[i] = hook
			return encode(doc, old)
		}
	}
	hooks["SessionStart"] = append(groups, map[string]any{"hooks": []any{hook}})
	return encode(doc, old)
}

// flatHook adds the session-start hook in the form Cursor and Copilot
// share (version 1, hooks.sessionStart: a list of hooks), or brings ours
// up to date.
func flatHook(old []byte, a Agent, rel string) ([]byte, error) {
	doc, err := object(old)
	if err != nil {
		return nil, err
	}
	if _, ok := doc["version"]; !ok {
		doc["version"] = 1
	}
	hooks, err := child(doc, "hooks")
	if err != nil {
		return nil, err
	}
	hs, err := list(hooks, "sessionStart")
	if err != nil {
		return nil, err
	}
	hook := map[string]any{"command": hookCommand(a, rel), "timeout": 10}
	if a == Copilot {
		hook = map[string]any{"type": "command", "command": hookCommand(a, rel), "timeoutSec": 10}
	}
	if i := ours(hs); i >= 0 {
		hs[i] = hook
	} else {
		hooks["sessionStart"] = append(hs, hook)
	}
	return encode(doc, old)
}

// ours is the index of our hook in hs, found by its command, or -1.
func ours(hs []any) int {
	for i, h := range hs {
		hm, _ := h.(map[string]any)
		if c, _ := hm["command"].(string); strings.Contains(c, hookMarker) {
			return i
		}
	}
	return -1
}
