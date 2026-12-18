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
		{"unhealthy and restarting after a crash, then healthy", []engine.Workload{
			running(engine.HealthUnhealthy), look(engine.StateRestarting, engine.HealthUnhealthy), running(engine.HealthStarting), running(engine.HealthHealthy),
		}, "", false},
		{"restarting until the timeout", []engine.Workload{running(engine.HealthUnhealthy), look(engine.StateRestarting, engine.HealthUnhealthy)},
			"dx_demo_db not ready after 1.5s: it's restarting", false},
		{"unhealthy and paused", []engine.Workload{look(engine.StatePaused, engine.HealthUnhealthy)}, "dx_demo_db is paused", false},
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

func TestWaitDone_JobPastReadyTimeout_WaitsUntilItExits(t *testing.T) {
	t.Parallel()
	running := engine.Workload{State: engine.StateRunning}
	exited := func(code int) engine.Workload { return engine.Workload{State: engine.StateExited, ExitCode: code} }
	tests := []struct {
		name    string
		looks   []engine.Workload
		cancel  bool
		wantErr string // "" is done
	}{
		{"runs past the ready timeout, exits 0", []engine.Workload{running, running, running, running, exited(0)}, false, ""},
		{"runs past the ready timeout, exits 1", []engine.Workload{running, running, running, running, exited(1)}, false, "dx_demo_db exited with code 1"},
		{"exits 1 at once", []engine.Workload{exited(1)}, false, "exited with code 1"},
		{"cancelled while it runs", []engine.Workload{running}, true, "dx_demo_db didn't finish: context canceled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := New(&seqEngine{looks: tt.looks}, "box", nil, Options{ReadyTimeout: 100 * time.Millisecond})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancel {
				time.AfterFunc(600*time.Millisecond, cancel)
			}

			err := r.waitDone(ctx, "dx_demo_db")

			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("waitDone = %v, want done", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("waitDone = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestWaitAwake_RestartAfterCrash_WaitsThrough(t *testing.T) {
	t.Parallel()
	look := func(state engine.State, health string) engine.Workload {
		return engine.Workload{State: state, Health: health}
	}
	tests := []struct {
		name    string
		woke    bool
		looks   []engine.Workload
		wantErr string // "" is ready
	}{
		{"woken, restarting unhealthy, then healthy", true, []engine.Workload{
			look(engine.StateRestarting, engine.HealthUnhealthy), look(engine.StateRunning, engine.HealthStarting), look(engine.StateRunning, engine.HealthHealthy),
		}, ""},
		{"woken, runs unhealthy", true, []engine.Workload{look(engine.StateRunning, engine.HealthUnhealthy)}, "dx_demo_db woke unhealthy"},
		{"restarting unhealthy, then healthy", false, []engine.Workload{
			look(engine.StateRestarting, engine.HealthUnhealthy), look(engine.StateRunning, engine.HealthHealthy),
		}, ""},
		{"exits with a healthcheck", false, []engine.Workload{look(engine.StateExited, engine.HealthUnhealthy)}, "dx_demo_db exited"},
		{"keeps restarting", true, []engine.Workload{{State: engine.StateRestarting, Health: engine.HealthUnhealthy, Restarts: restartLimit}}, "keeps restarting"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := New(&seqEngine{looks: tt.looks}, "box", nil, Options{ReadyTimeout: time.Second})
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()

			err := r.waitAwake(ctx, "dx_demo_db", nil, tt.woke)

			switch {
			case tt.wantErr == "" && err != nil:
				t.Fatalf("waitAwake = %v, want ready", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Fatalf("waitAwake = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
