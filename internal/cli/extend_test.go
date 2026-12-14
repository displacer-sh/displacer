package cli

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/wire"
)

func TestCommand_Extension_AddsCommandsAndFlags(t *testing.T) {
	var host *Host
	root := Command(Extension{Commands: func(h *Host, root *cobra.Command) {
		host = h
		extra := &cobra.Command{Use: "extra", Short: "An extension's command", GroupID: GroupTeam, Run: func(*cobra.Command, []string) {}}
		root.AddCommand(extra)
		team, _, err := root.Find([]string{"team"})
		if err != nil {
			t.Fatal(err)
		}
		team.AddCommand(&cobra.Command{Use: "more", Run: func(*cobra.Command, []string) {}})
	}})
	if host == nil {
		t.Fatal("Commands wasn't called with a Host")
	}
	for _, path := range [][]string{{"extra"}, {"team", "more"}, {"up"}} {
		if cmd, rest, err := root.Find(path); err != nil || len(rest) != 0 || cmd == root {
			t.Errorf("%v: not in the tree", path)
		}
	}
	extra, _, _ := root.Find([]string{"extra"})
	if extra.GroupID != GroupTeam {
		t.Errorf("extra's group = %q, want %q", extra.GroupID, GroupTeam)
	}
}

func TestDefaultString_FlagGivenOrNot_KeepsOrDefaults(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"not given", nil, "from settings"},
		{"given", []string{"--state", "from flag"}, "from flag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var v string
			cmd := &cobra.Command{Use: "x"}
			cmd.Flags().StringVar(&v, "state", "", "")
			if err := cmd.ParseFlags(tt.args); err != nil {
				t.Fatal(err)
			}
			DefaultString(cmd, "state", &v, "from settings")
			if v != tt.want {
				t.Errorf("v = %q, want %q", v, tt.want)
			}
		})
	}
}

func TestOrDash_EmptyOrNot_Cell(t *testing.T) {
	t.Parallel()
	if got := OrDash(""); got != "-" {
		t.Errorf(`OrDash("") = %q, want "-"`, got)
	}
	if got := OrDash("gpu"); got != "gpu" {
		t.Errorf(`OrDash("gpu") = %q, want "gpu"`, got)
	}
}

func TestNoRepos_Repos_EmptyListForMembers(t *testing.T) {
	t.Parallel()
	rpc, ok := NoRepos()[wire.MRepos]
	if !ok {
		t.Fatal("no MRepos RPC")
	}
	if len(rpc.From) != 1 || rpc.From[0] != mesh.KindMember {
		t.Errorf("From = %v, want members only", rpc.From)
	}
	out, err := rpc.Serve(context.Background(), nil, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if heads, ok := out.([]wire.RepoHead); !ok || heads == nil || len(heads) != 0 {
		t.Errorf("answer = %#v, want an empty, non-nil list", out)
	}
}
