package kube

import (
	"reflect"
	"testing"

	"displacer.sh/displacer/internal/engine"
)

func TestFrontendAttrs_ArgsAndTarget_BuildKitNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		b    engine.Build
		want map[string]string
	}{
		{"plain", engine.Build{}, map[string]string{"filename": "Dockerfile"}},
		{"args and target", engine.Build{Args: map[string]string{"A": "one"}, Target: "dev"},
			map[string]string{"filename": "Dockerfile", "build-arg:A": "one", "target": "dev"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := frontendAttrs("Dockerfile", tc.b); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("attrs = %v, want %v", got, tc.want)
			}
		})
	}
}
