package node

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// seqEngine answers Inspect with each of looks in turn, then the last one
// for good.
type seqEngine struct {
	engine.Engine
	mu    sync.Mutex
	looks []engine.Workload
}

func (e *seqEngine) Inspect(context.Context, string) (engine.Workload, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	w := e.looks[0]
	if len(e.looks) > 1 {
		e.looks = e.looks[1:]
	}
	w.Name = "dx_demo_db"
	return w, nil
}

func (e *seqEngine) Logs(context.Context, string, int) (string, error) { return pgLog, nil }

func TestWaitReady_HealthOverTime_FailsOnlyWhenItCantRecover(t *testing.T) {
	t.Parallel()
	look := func(state engine.State, health string) engine.Workload {
		return engine.Workload{State: state, Health: health}
	}
	running := func(health string) engine.Workload { return look(engine.StateRunning, health) }
	tests := []struct {
		name          string
		looks         []engine.Workload
		wantErr       string // "" is ready
		wantUnhealthy bool
	}{
		{"healthy at once", []engine.Workload{running(engine.HealthHealthy)}, "", false},
		{"unhealthy for a while, then healthy", []engine.Workload{
			running(engine.HealthStarting), running(engine.HealthUnhealthy), running(engine.HealthUnhealthy), running(engine.HealthHealthy),
		}, "", false},
		{"unhealthy until the timeout", []engine.Workload{running(engine.HealthStarting), running(engine.HealthUnhealthy)}, "dx_demo_db is unhealthy after", true},
		{"starting until the timeout", []engine.Workload{running(engine.HealthStarting)}, "dx_demo_db not ready", false},
		{"exits while starting", []engine.Workload{running(engine.HealthStarting), look(engine.StateExited, engine.HealthUnhealthy)}, "dx_demo_db exited", false},
		{"unhealthy and restarting after a crash", []engine.Workload{running(engine.HealthUnhealthy), look(engine.StateRestarting, engine.HealthUnhealthy)}, "dx_demo_db is restarting", false},
		{"no healthcheck, running", []engine.Workload{running("")}, "", false},
		{"restarting short of the limit, then healthy", []engine.Workload{
			{State: engine.StateRestarting, Restarts: restartLimit - 1}, running(engine.HealthHealthy),
		}, "", false},
		{"no healthcheck, keeps restarting", []engine.Workload{running(""), {State: engine.StateRestarting, Restarts: restartLimit}},
			"dx_demo_db keeps restarting (8 restarts): Error: Database is uninitialized", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := New(&seqEngine{looks: tt.looks}, "box", nil, Options{ReadyTimeout: 1500 * time.Millisecond})

			err := r.waitReady(context.Background(), "dx_demo_db")

			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("waitReady = %v, want ready", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("waitReady = %v, want %q", err, tt.wantErr)
			}
			if got := errors.Is(err, wire.ErrUnhealthy); got != tt.wantUnhealthy {
				t.Errorf("errors.Is(ErrUnhealthy) = %v, want %v", got, tt.wantUnhealthy)
			}
			if got := wire.IsUnhealthy(errors.New(err.Error())); got != tt.wantUnhealthy {
				t.Errorf("IsUnhealthy(its words) = %v, want %v", got, tt.wantUnhealthy)
			}
		})
	}
}
