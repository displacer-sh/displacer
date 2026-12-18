package dockerapi

import (
	"testing"

	"github.com/moby/moby/api/types/container"

	"displacer.sh/displacer/internal/engine"
)

func TestRestartPolicy_Spec_AsDockerTakesIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		spec engine.Spec
		want container.RestartPolicy
	}{
		{"none set", engine.Spec{}, container.RestartPolicy{Name: container.RestartPolicyUnlessStopped}},
		{"no", engine.Spec{Restart: engine.Restart{Policy: engine.RestartNo}}, container.RestartPolicy{Name: container.RestartPolicyDisabled}},
		{"always", engine.Spec{Restart: engine.Restart{Policy: engine.RestartAlways}}, container.RestartPolicy{Name: container.RestartPolicyAlways}},
		{"on-failure:3", engine.Spec{Restart: engine.Restart{Policy: engine.RestartOnFailure, MaxRetries: 3}},
			container.RestartPolicy{Name: container.RestartPolicyOnFailure, MaximumRetryCount: 3}},
		{"a job, whatever it says", engine.Spec{Job: true, Restart: engine.Restart{Policy: engine.RestartAlways}}, container.RestartPolicy{Name: container.RestartPolicyDisabled}},
	}
	for _, tt := range tests {
		if got := restartPolicy(tt.spec); got != tt.want {
			t.Errorf("%s: restartPolicy = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}
