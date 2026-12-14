package controller

import (
	"reflect"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

func TestAdoption_LabelSchema_MissingIsVersion1NewerIsLeftAlone(t *testing.T) {
	t.Parallel()
	p := plan{slots: map[string]want{"laptop/api": {real: true}, "laptop/db": {target: "pg", proj: "demo"}}}
	fp := func(string) string { return "fp-api" }
	api := func(schema int) wire.ContainerState {
		return wire.ContainerState{Service: "api", Role: "service", State: "running", Fingerprint: "fp-api", LabelSchema: schema}
	}
	newer := engine.SchemaVersion + 1
	tests := []struct {
		name      string
		have      []wire.ContainerState
		wantKeep  []string
		wantStale []string
	}{
		{"no label (an older build made it): adopted", []wire.ContainerState{api(0)}, []string{"laptop/api"}, nil},
		{"label 1: adopted", []wire.ContainerState{api(1)}, []string{"laptop/api"}, nil},
		{"label from the future: not adopted", []wire.ContainerState{api(newer)}, nil, nil},
		{
			"future container the plan has no place for: not removed",
			[]wire.ContainerState{{Service: "old", Role: "service", State: "running", LabelSchema: newer}}, nil, nil,
		},
		{
			"future proxy for a gone service: not removed",
			[]wire.ContainerState{{Service: "old", Role: "proxy", State: "running", LabelSchema: newer}}, nil, nil,
		},
		{
			"no label, no place in the plan: still removed",
			[]wire.ContainerState{{Service: "old", Role: "service", State: "running"}}, nil, []string{"old/service"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			keep, stale := adoption("laptop", p, tt.have, fp)
			var gotStale []string
			for _, cs := range stale {
				gotStale = append(gotStale, cs.Service+"/"+cs.Role)
			}
			if !reflect.DeepEqual(keep, tt.wantKeep) || !reflect.DeepEqual(gotStale, tt.wantStale) {
				t.Errorf("keep = %v stale = %v, want %v and %v", keep, gotStale, tt.wantKeep, tt.wantStale)
			}
		})
	}
}

func TestNewerNote_Container_SaysToUpgrade(t *testing.T) {
	t.Parallel()
	cs := wire.ContainerState{Service: "api", LabelSchema: engine.SchemaVersion + 4}
	got := newerNote("box", cs)
	for _, w := range []string{"api", "box", "newer displacer", "upgrade displacer", "left alone"} {
		if !strings.Contains(got, w) {
			t.Errorf("note %q lacks %q", got, w)
		}
	}
	if newerLabels(wire.ContainerState{}) || newerLabels(wire.ContainerState{LabelSchema: 1}) {
		t.Error("a container without a newer label is flagged")
	}
}
