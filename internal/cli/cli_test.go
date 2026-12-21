package cli

import (
	"strings"
	"testing"
)

func TestNewRootCmd_OpenCore_ListsEveryCommand(t *testing.T) {
	root := newRootCmd(Extension{})
	var shown []string
	for _, c := range root.Commands() {
		if c.IsAvailableCommand() {
			shown = append(shown, c.Name())
		}
	}
	want := "up down ps logs run port shift sync offline online fork unfork team machine env registry need done mcp init role doctor agent hub daemon version completion"
	if got := strings.Join(shown, " "); got != want {
		t.Errorf("top-level commands\n got %s\nwant %s", got, want)
	}
	for _, sub := range [][]string{{"hub", "join"}, {"hub", "forget"}, {"mcp", "brief"}, {"team", "own"}, {"team", "share"}, {"team", "create"}, {"team", "leave"},
		{"machine", "add"}, {"env", "set"}} {
		if cmd, rest, err := root.Find(sub); err != nil || len(rest) != 0 || !cmd.IsAvailableCommand() {
			t.Errorf("%v: not a visible command", sub)
		}
	}
}
