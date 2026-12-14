package agentsetup

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDetect_RepositoryFiles_PicksTheirAgents(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  []Agent
	}{
		{"nothing falls back to Claude Code", nil, []Agent{Claude}},
		{"AGENTS.md and .mcp.json name no one", []string{"AGENTS.md", ".mcp.json"}, []Agent{Claude}},
		{"CLAUDE.md", []string{"CLAUDE.md"}, []Agent{Claude}},
		{"codex and gemini", []string{".codex/config.toml", "GEMINI.md"}, []Agent{Codex, Gemini}},
		{"cursor rules", []string{".cursorrules"}, []Agent{Cursor}},
		{"copilot instructions", []string{".github/copilot-instructions.md"}, []Agent{Copilot}},
		{"vs code mcp", []string{".vscode/mcp.json"}, []Agent{Copilot}},
		{"a workflow is not copilot", []string{".github/workflows/ci.yml"}, []Agent{Claude}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for _, f := range tt.files {
				write(t, filepath.Join(root, f), "")
			}
			if got := Detect(root); !slices.Equal(got, tt.want) {
				t.Errorf("Detect = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseAgent_Names_RoundTrip(t *testing.T) {
	for _, a := range All {
		if got, err := ParseAgent(strings.ToUpper(string(a))); err != nil || got != a {
			t.Errorf("ParseAgent(%s) = %v, %v", a, got, err)
		}
	}
	if _, err := ParseAgent("vim"); err == nil {
		t.Error("want an error for vim")
	}
}

func TestHookOutput_EachAgent_ItsShape(t *testing.T) {
	tests := []struct {
		agent       Agent
		brief, want string
	}{
		{Claude, "hi\n", "hi\n"},
		{Claude, "", ""},
		{Codex, "hi\n", "hi\n"},
		{Cursor, "hi\n", `{"additional_context":"hi\n"}` + "\n"},
		{Cursor, "", "{}\n"},
		{Gemini, "hi\n", `{"hookSpecificOutput":{"additionalContext":"hi\n","hookEventName":"SessionStart"}}` + "\n"},
		{Gemini, "", "{}\n"},
		{Copilot, "hi\n", `{"additionalContext":"hi\n"}` + "\n"},
	}
	for _, tt := range tests {
		t.Run(string(tt.agent)+"/"+strings.TrimSpace(tt.brief), func(t *testing.T) {
			if got := string(HookOutput(tt.agent, tt.brief)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
