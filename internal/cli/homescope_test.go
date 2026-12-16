package cli

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/daemon"
)

func TestAskScope_Answers_PickAScope(t *testing.T) {
	plan := daemon.HomePlan{Project: "shop", Ask: true, Choices: []daemon.HomeChoice{
		{Scope: "base", Label: "the base only", Cost: "2 containers"},
		{Scope: "worktree", Label: "the base and worktree a", Cost: "3 containers"},
		{Scope: "all", Label: "the base and every worktree (2)", Cost: "5 containers"},
	}}
	tests := []struct {
		in, want string
		err      bool
	}{
		{"1\n", "base", false},
		{"3\n", "all", false},
		{"worktree\n", "worktree", false},
		{"\n", "", true},
		{"", "", true},
		{"9\n", "", true},
	}
	for _, tt := range tests {
		got, err := askScope(strings.NewReader(tt.in), plan)
		if got != tt.want || (err != nil) != tt.err {
			t.Errorf("askScope(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
}
