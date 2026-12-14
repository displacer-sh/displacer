package agentsetup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestApply_EachAgent_WritesItsFilesThenNothing(t *testing.T) {
	tests := []struct {
		agent Agent
		paths []string
		want  map[string][]string // file: what it must contain
	}{
		{Claude, []string{".mcp.json", ".claude/settings.json", "AGENTS.md"}, map[string][]string{
			".mcp.json":             {`"type": "stdio"`, `"args": [`, `"--project",`, `"example"`},
			".claude/settings.json": {`"SessionStart"`, `displacer mcp brief --project \"$CLAUDE_PROJECT_DIR/example\" || true`},
		}},
		{Codex, []string{".codex/config.toml", ".codex/hooks.json", "AGENTS.md"}, map[string][]string{
			".codex/config.toml": {"[mcp_servers.displacer]\ncommand = \"displacer\"\nargs = [\"mcp\", \"--project\", \"example\"]\n"},
			".codex/hooks.json":  {`"SessionStart"`, `"timeout": 10`, `brief --agent codex --project \"$(git rev-parse --show-toplevel)/example\" || true`},
		}},
		{Cursor, []string{".cursor/mcp.json", ".cursor/hooks.json", "AGENTS.md"}, map[string][]string{
			".cursor/mcp.json":   {`"${workspaceFolder}/example"`, `"type": "stdio"`},
			".cursor/hooks.json": {`"version": 1`, `"sessionStart"`, `brief --agent cursor --project \"$CURSOR_PROJECT_DIR/example\" || echo '{}'`},
		}},
		{Gemini, []string{".gemini/settings.json", ".gemini/settings.json", ".gemini/settings.json", "AGENTS.md"}, map[string][]string{
			".gemini/settings.json": {`"mcpServers"`, `"SessionStart"`, `"timeout": 10000`, `"$GEMINI_PROJECT_DIR/example\" || echo '{}'`,
				`"fileName": [`, `"AGENTS.md",`, `"GEMINI.md"`},
		}},
		{Copilot, []string{".mcp.json", ".github/hooks/displacer.json", "AGENTS.md"}, map[string][]string{
			".mcp.json":                    {`"type": "stdio"`},
			".github/hooks/displacer.json": {`"version": 1`, `"sessionStart"`, `"timeoutSec": 10`, `brief --agent copilot --project`},
		}},
	}
	for _, tt := range tests {
		t.Run(string(tt.agent), func(t *testing.T) {
			root := t.TempDir()
			o := Options{Root: root, ProjectDir: filepath.Join(root, "example"), Agents: []Agent{tt.agent}}
			ch, err := Apply(o)
			if err != nil {
				t.Fatal(err)
			}
			var paths []string
			for _, c := range ch {
				paths = append(paths, c.Path)
			}
			if !slices.Equal(paths, tt.paths) {
				t.Fatalf("changed %v, want %v", paths, tt.paths)
			}
			for file, subs := range tt.want {
				b, err := os.ReadFile(filepath.Join(root, file))
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range subs {
					if !strings.Contains(string(b), s) {
						t.Errorf("%s lacks %q:\n%s", file, s, b)
					}
				}
			}
			if again, err := Apply(o); err != nil || len(again) != 0 {
				t.Fatalf("second run = %v, %v; want no changes", again, err)
			}
		})
	}
}

func TestApply_EachAgentWithExistingFiles_KeepsOtherEntries(t *testing.T) {
	tests := []struct {
		agent    Agent
		existing map[string]string
		keep     map[string][]string // file: what must still be there
	}{
		{Claude, map[string]string{
			".mcp.json":             `{"mcpServers":{"other":{"command":"x"}}}`,
			".claude/settings.json": `{"permissions":{"allow":["Bash(ls)"]},"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo hi"}]}]}}`,
			"CLAUDE.md":             "# Rules\n\nBe nice.",
		}, map[string][]string{
			".mcp.json":             {`"other"`, `"displacer"`},
			".claude/settings.json": {`"Bash(ls)"`, `echo hi`, `displacer mcp brief`},
			"CLAUDE.md":             {"# Rules\n\nBe nice.\n\n" + beginMark},
		}},
		{Codex, map[string]string{
			".codex/config.toml": "# ours\nmodel = \"o5\"\n\n[mcp_servers.other]\ncommand = \"x\"\n",
			".codex/hooks.json":  `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo bye"}]}]}}`,
		}, map[string][]string{
			".codex/config.toml": {"# ours\nmodel = \"o5\"\n\n[mcp_servers.other]\ncommand = \"x\"\n\n[mcp_servers.displacer]\n"},
			".codex/hooks.json":  {`"Stop"`, `echo bye`, `"SessionStart"`},
		}},
		{Cursor, map[string]string{
			".cursor/mcp.json":   `{"mcpServers":{"other":{"command":"x"}}}`,
			".cursor/hooks.json": `{"version":1,"hooks":{"sessionStart":[{"command":"./warm.sh"}],"stop":[{"command":"./bye.sh"}]}}`,
		}, map[string][]string{
			".cursor/mcp.json":   {`"other"`, `"displacer"`},
			".cursor/hooks.json": {`./warm.sh`, `./bye.sh`, `--agent cursor`},
		}},
		{Gemini, map[string]string{
			".gemini/settings.json": `{"theme":"Dracula","context":{"fileName":"CONTEXT.md"},"mcpServers":{"other":{"command":"x"}}}`,
		}, map[string][]string{
			".gemini/settings.json": {`"Dracula"`, `"other"`, `"displacer"`, `"AGENTS.md",`, `"CONTEXT.md"`},
		}},
		{Copilot, map[string]string{
			".mcp.json":                    `{"mcpServers":{"other":{"type":"local","command":"x"}}}`,
			".github/hooks/displacer.json": `{"version":1,"hooks":{"preToolUse":[{"type":"command","command":"./check.sh"}]}}`,
		}, map[string][]string{
			".mcp.json":                    {`"other"`, `"displacer"`},
			".github/hooks/displacer.json": {`./check.sh`, `"sessionStart"`},
		}},
	}
	for _, tt := range tests {
		t.Run(string(tt.agent), func(t *testing.T) {
			root := t.TempDir()
			for p, s := range tt.existing {
				write(t, filepath.Join(root, p), s)
			}
			o := Options{Root: root, ProjectDir: root, Agents: []Agent{tt.agent}}
			if _, err := Apply(o); err != nil {
				t.Fatal(err)
			}
			for file, subs := range tt.keep {
				b, _ := os.ReadFile(filepath.Join(root, file))
				for _, s := range subs {
					if !strings.Contains(string(b), s) {
						t.Errorf("%s lacks %q:\n%s", file, s, b)
					}
				}
			}
			if again, err := Apply(o); err != nil || len(again) != 0 {
				t.Fatalf("second run = %v, %v; want no changes", again, err)
			}
		})
	}
}

func TestApply_ClaudeAndCopilot_ShareOneMCPJSON(t *testing.T) {
	root := t.TempDir()
	ch, err := Apply(Options{Root: root, ProjectDir: root, Agents: []Agent{Copilot, Claude}})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range ch {
		if c.Path == ".mcp.json" {
			n++
		}
	}
	if n != 1 || len(ch) != 4 {
		t.Errorf("changes = %v; want .mcp.json once, both hooks, AGENTS.md", ch)
	}
	var mcp struct {
		MCPServers map[string]struct{ Args []string } `json:"mcpServers"`
	}
	readJSON(t, filepath.Join(root, ".mcp.json"), &mcp)
	if got := strings.Join(mcp.MCPServers["displacer"].Args, " "); got != "mcp" {
		t.Errorf("args = %q", got)
	}
}

func TestApply_NoAgents_SetsUpThoseDetected(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".cursor", "rules", "x.mdc"), "")
	ch, err := Apply(Options{Root: root, ProjectDir: root})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ch {
		if strings.HasPrefix(c.Path, ".claude") || c.Path == ".mcp.json" {
			t.Errorf("wrote %s for an agent the repository doesn't use", c.Path)
		}
	}
	if len(ch) != 3 {
		t.Errorf("changes = %v", ch)
	}
}

func TestNestedHook_ProjectMoved_UpdatesOursInPlace(t *testing.T) {
	old, err := nestedHook(nil, Claude, "a")
	if err != nil {
		t.Fatal(err)
	}
	got, err := nestedHook(old, Claude, "b")
	if err != nil {
		t.Fatal(err)
	}
	var st struct {
		Hooks map[string][]struct {
			Hooks []struct{ Command string } `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(got, &st); err != nil {
		t.Fatal(err)
	}
	g := st.Hooks["SessionStart"]
	if len(g) != 1 || len(g[0].Hooks) != 1 || !strings.Contains(g[0].Hooks[0].Command, `$CLAUDE_PROJECT_DIR/b"`) {
		t.Errorf("hooks = %+v", g)
	}
}

func TestNotesMD_EarlierSection_ReplacedInPlace(t *testing.T) {
	old := "top\n" + beginMark + "\nstale\n" + endMark + "\nbottom\n"
	got := string(notesMD([]byte(old), "."))
	if strings.Contains(got, "stale") || !strings.HasPrefix(got, "top\n"+beginMark) || !strings.HasSuffix(got, endMark+"\nbottom\n") {
		t.Errorf("got %q", got)
	}
}

func TestApply_ProjectOutsideRoot_Fails(t *testing.T) {
	if _, err := Apply(Options{Root: t.TempDir(), ProjectDir: t.TempDir()}); err == nil {
		t.Error("want an error")
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, p string, v any) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}
