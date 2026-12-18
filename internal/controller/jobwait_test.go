package controller

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/compose"
)

func TestWaitSaying_JobOrService_SaysStillRunningOnlyForAJob(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		svc       string
		runs      time.Duration // how long the wait takes
		cancel    bool          // ctx ends while it waits
		err       error
		wantSaid  bool
		wantError string
	}{
		{"a long job", "migrate", 120 * time.Millisecond, false, nil, true, ""},
		{"a job that fails", "migrate", 120 * time.Millisecond, false, errors.New("migrate exited with code 1"), true, "code 1"},
		{"a job cancelled", "migrate", time.Hour, true, nil, true, "context canceled"},
		{"a service", "api", 120 * time.Millisecond, false, nil, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var said []string
			c := New(Deps{Project: &compose.Project{Name: "demo", Services: map[string]*compose.Service{
				"migrate": {Name: "migrate", JobFor: []string{"api"}},
				"api":     {Name: "api", DependsOn: []string{"migrate"}},
			}}, OnEvent: func(e Event) {
				mu.Lock()
				said = append(said, e.Message)
				mu.Unlock()
			}})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancel {
				time.AfterFunc(120*time.Millisecond, cancel)
			}

			err := c.waitSaying(ctx, tt.svc, "box", 20*time.Millisecond, func(ctx context.Context) error {
				select {
				case <-time.After(tt.runs):
					return tt.err
				case <-ctx.Done():
					return ctx.Err()
				}
			})

			if tt.wantError == "" && err != nil || tt.wantError != "" && (err == nil || !strings.Contains(err.Error(), tt.wantError)) {
				t.Fatalf("waitSaying = %v, want %q", err, tt.wantError)
			}
			mu.Lock()
			defer mu.Unlock()
			got := len(said) > 0 && strings.HasPrefix(said[0], tt.svc+" is still running on box (")
			if got != tt.wantSaid {
				t.Errorf("said %q, want still running: %v", said, tt.wantSaid)
			}
		})
	}
}
