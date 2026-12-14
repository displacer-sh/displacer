package marks

import (
	"slices"
	"strings"
)

// codingRule names a coding agent from the name its MCP client gives
// (daemon.CodingAgent.Client) or title, by the first rule whose match it
// contains (a match under four letters must be a whole word), and says
// which mark it shows. slug "" shows displacer's agent glyph, where the
// mark's owner forbids this use: Codex (OpenAI's Marks usage terms must be
// agreed first), Kiro (AWS: plain text only) and VS Code (Microsoft).
type codingRule struct {
	slug, match, name string
}

// codingRules are tried in order: claude-code before claude.
var codingRules = []codingRule{
	{"claude", "claude-code", "Claude Code"},
	{"claude", "claude", "Claude"},
	{"", "codex", "Codex"},
	{"cursor", "cursor", "Cursor"},
	{"googlegemini", "gemini", "Gemini CLI"},
	{"githubcopilot", "copilot", "GitHub Copilot"},
	{"windsurf", "windsurf", "Windsurf"},
	{"cline", "cline", "Cline"},
	{"zedindustries", "zed", "Zed"},
	{"opencode", "opencode", "opencode"},
	{"warp", "warp", "Warp"},
	{"jetbrains", "jetbrains", "JetBrains"},
	{"qwen", "qwen", "Qwen Code"},
	{"goose", "goose", "Goose"},
	{"", "kiro", "Kiro"},
	{"amp", "amp", "Amp"},
	{"", "visual studio code", "VS Code"},
}

// codingRuleFor is the rule for a client's name and title, or nil.
func codingRuleFor(client, title string) *codingRule {
	text := strings.ToLower(client + " " + title)
	words := strings.FieldsFunc(text, func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') })
	for i, r := range codingRules {
		if len(r.match) >= 4 && strings.Contains(text, r.match) || slices.Contains(words, r.match) {
			return &codingRules[i]
		}
	}
	return nil
}

// Agent names a coding agent from its MCP client's name and title, and
// says its mark's slug ("" for displacer's agent glyph); ok is false for
// one no rule knows.
func Agent(client, title string) (slug, name string, ok bool) {
	if r := codingRuleFor(client, title); r != nil {
		return r.slug, r.name, true
	}
	return "", "", false
}
