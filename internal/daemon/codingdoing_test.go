package daemon

import (
	"testing"

	"displacer.sh/displacer/internal/controller"
)

func TestDoing_Calls_SayWhatTheAgentIsAt(t *testing.T) {
	cases := []struct {
		name string
		call controller.Call
		want string
	}{
		{"edit", controller.Call{Tool: "displacer_need", Args: map[string]any{"service": "api", "intent": "edit"}}, "editing api"},
		{"loadtest", controller.Call{Tool: "displacer_need", Args: map[string]any{"service": "db", "intent": "loadtest"}}, "load-testing db"},
		{"sync", controller.Call{Tool: "displacer_sync"}, "running its branch"},
		{"fork", controller.Call{Tool: "displacer_fork", Args: map[string]any{"service": "web"}}, "running its own web"},
		{"read only", controller.Call{Tool: "displacer_status"}, ""},
		{"failed", controller.Call{Tool: "displacer_sync", Error: "no worktree"}, ""},
		{"no service", controller.Call{Tool: "displacer_need", Args: map[string]any{"intent": "edit"}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := doing(c.call); got != c.want {
				t.Errorf("doing = %q, want %q", got, c.want)
			}
		})
	}
}

func TestCodingBook_NoteDoing_KeepsLastSaid(t *testing.T) {
	var b codingBook
	a := b.add(CodingAgent{Client: "claude-code"})
	b.noteDoing(a.ID, "editing api")
	b.noteDoing(a.ID, "")
	b.noteDoing(a.ID+1, "nobody")
	if got, _ := b.get(a.ID); got.Doing != "editing api" {
		t.Errorf("Doing = %q, want %q", got.Doing, "editing api")
	}
}
