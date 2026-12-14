package agentsetup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPinned_EachAgentConfig_ReadsItsProject(t *testing.T) {
	tests := []struct {
		name, path, body, want string
	}{
		{"claude at the top", ".mcp.json", `{"mcpServers":{"displacer":{"command":"displacer","args":["mcp"]}}}`, "."},
		{"claude below", ".mcp.json", `{"mcpServers":{"displacer":{"args":["mcp","--project","example"]}}}`, "example"},
		{"cursor", ".cursor/mcp.json", `{"mcpServers":{"displacer":{"args":["mcp","--project","${workspaceFolder}/svc/api"]}}}`, filepath.FromSlash("svc/api")},
		{"cursor at the top", ".cursor/mcp.json", `{"mcpServers":{"displacer":{"args":["mcp","--project","${workspaceFolder}"]}}}`, "."},
		{"gemini", ".gemini/settings.json", `{"mcpServers":{"displacer":{"args":["mcp","--project","example"]}}}`, "example"},
		{"codex", ".codex/config.toml", "[mcp_servers.displacer]\ncommand = \"displacer\"\nargs = [\"mcp\", \"--project\", \"example\"]\n", "example"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, filepath.FromSlash(tt.path)), tt.body)
			got, ok := Pinned(root)
			if !ok || got != tt.want {
				t.Fatalf("Pinned = %q, %v; want %q", got, ok, tt.want)
			}
		})
	}
}

func TestPinned_NoDisplacerServer_NotPinned(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"other":{"command":"x"}}}`)
	if got, ok := Pinned(root); ok {
		t.Fatalf("Pinned = %q, true; want not pinned", got)
	}
}

func TestApply_RepoSetUpForAnotherProject_RefusesAndWritesNothing(t *testing.T) {
	root := t.TempDir()
	if _, err := Apply(Options{Root: root, ProjectDir: root, Agents: []Agent{Claude}}); err != nil {
		t.Fatal(err)
	}
	before := read(t, root, ".mcp.json")
	sub := filepath.Join(root, "example")
	write(t, filepath.Join(root, ".git", "HEAD"), "ref: refs/heads/main\n") // so Check finds the repository's top
	write(t, filepath.Join(sub, "compose.yaml"), "services: {}\n")
	_, err := Apply(Options{Root: root, ProjectDir: sub, Agents: []Agent{Claude}})
	e, ok := IsOtherProject(err)
	if !ok || e.Have != "." || e.Want != "example" {
		t.Fatalf("err = %v; want an OtherProjectError from . to example", err)
	}
	if got := read(t, root, ".mcp.json"); got != before {
		t.Fatalf(".mcp.json changed:\n%s", got)
	}
	st, err := Check(sub)
	if err != nil || st.Other != "." || st.Done() {
		t.Fatalf("Check = %+v, %v; want Other \".\" and not done", st, err)
	}
}

func TestApply_Replace_RepointsTheRepo(t *testing.T) {
	root := t.TempDir()
	if _, err := Apply(Options{Root: root, ProjectDir: root, Agents: []Agent{Claude}}); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "example")
	if _, err := Apply(Options{Root: root, ProjectDir: sub, Agents: []Agent{Claude}, Replace: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := Pinned(root); got != "example" {
		t.Fatalf("Pinned = %q; want example", got)
	}
	if _, err := Apply(Options{Root: root, ProjectDir: sub, Agents: []Agent{Claude}}); err != nil {
		t.Fatalf("again for the same project: %v", err)
	}
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
