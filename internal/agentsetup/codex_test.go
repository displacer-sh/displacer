package agentsetup

import (
	"testing"
)

func TestCodexConfig_Cases_EditsOnlyOurTable(t *testing.T) {
	const ours = "[mcp_servers.displacer]\ncommand = \"displacer\"\nargs = [\"mcp\"]\n"
	tests := []struct {
		name, old, want string
		wantErr         bool
	}{
		{name: "empty file", old: "", want: ours},
		{name: "appended after other settings", old: "model = \"o5\"", want: "model = \"o5\"\n\n" + ours},
		{name: "already current is left alone", old: "# mine\n" + ours, want: "# mine\n" + ours},
		{
			name: "stale args replaced, other keys and tables kept",
			old:  "[mcp_servers.displacer]\ncommand = \"old\"\nargs = [\"mcp\", \"--project\", \"x\"]\nstartup_timeout_sec = 20\n\n[mcp_servers.displacer.env]\nA = \"1\"\n",
			want: "[mcp_servers.displacer]\ncommand = \"displacer\"\nargs = [\"mcp\"]\nstartup_timeout_sec = 20\n\n[mcp_servers.displacer.env]\nA = \"1\"\n",
		},
		{name: "quoted header found", old: "[mcp_servers.\"displacer\"] # here\nargs = []\n", want: "[mcp_servers.\"displacer\"] # here\ncommand = \"displacer\"\nargs = [\"mcp\"]\n"},
		{name: "inline table is left to a person", old: "mcp_servers = { displacer = { command = \"x\" } }\n", wantErr: true},
		{name: "not TOML", old: "[[[", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := codexConfig([]byte(tt.old), ".")
			if tt.wantErr {
				if err == nil {
					t.Fatalf("want an error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}
