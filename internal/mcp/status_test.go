package mcp

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/wire"
)

func TestFormatStatus_NodeVersions_BuildAndNoteWhenNotOK(t *testing.T) {
	st := controller.Status{Project: "demo", LocalNode: "laptop", Nodes: []controller.NodeStatus{
		{Name: "laptop", Local: true, Connected: true, Build: "0.2.0"},
		{Name: "pg", Connected: true, Path: "direct", Build: "0.2.0", Compat: &wire.Compat{State: wire.CompatOK, Note: "compatible"}},
		{Name: "old", Connected: true, Path: "relay", Legacy: true,
			Compat: &wire.Compat{State: wire.CompatOlder, Note: "a build from before versions"}},
	}}
	out := formatStatus(st)
	for _, want := range []string{
		"laptop: this machine, displacer 0.2.0\n",
		"pg: linked, direct, displacer 0.2.0\n",
		"old: linked, relay; older: a build from before versions\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("status lacks %q:\n%s", want, out)
		}
	}
}
