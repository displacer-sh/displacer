package marks

import "testing"

func TestAgent_ClientNames_NameAndMark(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, client, title string
		slug, agent         string
		ok                  bool
	}{
		{"claude code", "claude-code", "", "claude", "Claude Code", true},
		{"by title", "mcp-client", "Cursor", "cursor", "Cursor", true},
		{"owner forbids the mark", "codex-mcp-client", "", "", "Codex", true},
		{"short match is a whole word", "zed", "", "zedindustries", "Zed", true},
		{"short match inside a word", "amazed", "", "", "", false},
		{"unknown", "my-tool", "", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			slug, name, ok := Agent(tt.client, tt.title)
			if slug != tt.slug || name != tt.agent || ok != tt.ok {
				t.Errorf("Agent(%q, %q) = %q %q %v, want %q %q %v", tt.client, tt.title, slug, name, ok, tt.slug, tt.agent, tt.ok)
			}
		})
	}
}
