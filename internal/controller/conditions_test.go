package controller

import (
	"maps"
	"testing"

	"displacer.sh/displacer/internal/wire"
)

func TestSpecFor_DependsOn_CarriesEachCondition(t *testing.T) {
	t.Parallel()
	p := testProject("app", "cache", "db", "migrate")
	app := p.Services["app"]
	app.DependsOn, app.Healthy = []string{"cache", "db", "migrate"}, []string{"db"}
	p.Services["migrate"].JobFor = []string{"app"}
	tests := []struct {
		svc  string
		want map[string]string
	}{
		{"app", map[string]string{"cache": wire.DependsStarted, "db": wire.DependsHealthy, "migrate": wire.DependsCompleted}},
		{"db", nil},
	}
	for _, tt := range tests {
		if got := SpecFor(p, "demo", tt.svc).Conditions; !maps.Equal(got, tt.want) || (got == nil) != (tt.want == nil) {
			t.Errorf("SpecFor(%s).Conditions = %v, want %v", tt.svc, got, tt.want)
		}
	}
}
