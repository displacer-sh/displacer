package dockerengine

import (
	"maps"
	"testing"
)

func TestGrouped_Labels_AddsComposeGroup(t *testing.T) {
	tests := []struct {
		name         string
		labels       map[string]string
		project, svc string
		unchanged    bool
	}{
		{name: "service", labels: map[string]string{"io.displacer.project": "shop", "io.displacer.service": "postgres", "io.displacer.role": "service"},
			project: "displacer-shop", svc: "postgres"},
		{name: "proxy", labels: map[string]string{"io.displacer.project": "shop", "io.displacer.service": "postgres", "io.displacer.role": "proxy"},
			project: "displacer-shop", svc: "postgres-proxy"},
		{name: "owner scoped", labels: map[string]string{"io.displacer.project": "0123456789ab.My.App", "io.displacer.service": "api"},
			project: "displacer-0123456789ab-my-app", svc: "api"},
		{name: "no project", labels: map[string]string{"io.displacer.role": "volume-helper"}, unchanged: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := maps.Clone(tt.labels)
			got := grouped(tt.labels)
			if !maps.Equal(tt.labels, before) {
				t.Fatalf("grouped changed its argument: %v", tt.labels)
			}
			if tt.unchanged {
				if !maps.Equal(got, before) {
					t.Fatalf("got %v, want %v", got, before)
				}
				return
			}
			if got[composeProject] != tt.project || got[composeService] != tt.svc {
				t.Fatalf("got project %q service %q, want %q %q", got[composeProject], got[composeService], tt.project, tt.svc)
			}
		})
	}
}
