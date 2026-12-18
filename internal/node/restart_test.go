package node

import (
	"context"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

func TestRunService_RestartPolicy_AppliedAndDoneOnExit0(t *testing.T) {
	tests := []struct {
		name        string
		restart     string
		exit        int
		wantDocker  string // the restart policy Docker is given
		wantErr     string
		wantState   string
		wantLabeled bool
	}{
		{"unset restarts unless stopped", "", 0, "unless-stopped", "", "running", false},
		{"always", "always", 0, "always", "", "running", true},
		{"no, exit 0 is done", "no", 0, "no", "", StateDone, true},
		{"no, exit 1 fails", "no", 1, "no", "exited", "exited", true},
		{"on-failure, exit 0 is done", "on-failure:3", 0, "on-failure", "", StateDone, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			f.jobExit = tt.exit
			r := New(d, "box", nil, Options{ReadyTimeout: 2 * time.Second})

			err := r.RunService(context.Background(), wire.ServiceSpec{Project: "demo", Service: "init", Image: "busybox", Restart: tt.restart})

			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err %v, want %q", err, tt.wantErr)
			}
			if len(f.created) != 1 || f.created[0].Restart != tt.wantDocker || isJob(f.created[0].Labels) {
				t.Fatalf("created %+v, want one service with restart %s", f.created, tt.wantDocker)
			}
			if got := f.created[0].Labels[LabelRestart] != ""; got != tt.wantLabeled {
				t.Errorf("labeled %v, want %v", got, tt.wantLabeled)
			}
			st, err := r.Status(context.Background(), "demo")
			if err != nil || len(st) != 1 || st[0].State != tt.wantState {
				t.Fatalf("status %+v, %v; want state %s", st, err, tt.wantState)
			}
		})
	}
}

func TestEnsureAwake_FinishedRestartNo_NotRunAgain(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
	ctx := context.Background()
	if err := r.RunService(ctx, wire.ServiceSpec{Project: "demo", Service: "init", Image: "busybox", Restart: "no"}); err != nil {
		t.Fatal(err)
	}
	if err := r.RunService(ctx, wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", DependsOn: []string{"init"}}); err != nil {
		t.Fatal(err)
	}
	f.containers[r.containerName("demo", "api", "service")].running = false // asleep
	f.containers[r.containerName("demo", "init", "service")].ran = false    // would show a second run
	if err := r.ensureAwake(ctx, "demo", "api", map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	if f.containers[r.containerName("demo", "init", "service")].ran {
		t.Error("waking api ran its finished restart: no dependency again")
	}
}

func TestRunsOnce_Labels_JobOrRestartNoOrOnFailure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		labels map[string]string
		want   bool
	}{
		{map[string]string{LabelJob: "true"}, true},
		{map[string]string{LabelRestart: "no"}, true},
		{map[string]string{LabelRestart: "on-failure:2"}, true},
		{map[string]string{LabelRestart: "always"}, false},
		{map[string]string{}, false},
	}
	for _, tt := range tests {
		if got := runsOnce(tt.labels); got != tt.want {
			t.Errorf("runsOnce(%v) = %v, want %v", tt.labels, got, tt.want)
		}
		if got := sleeperOf("c", tt.labels, true).job; got != tt.want {
			t.Errorf("sleeperOf(%v).job = %v, want %v: one that runs once never sleeps", tt.labels, got, tt.want)
		}
	}
}

func TestReadyNow_RunsOnceExited_DoneOnlyOnExit0(t *testing.T) {
	t.Parallel()
	once := map[string]string{LabelRestart: "no"}
	tests := []struct {
		name     string
		ci       engine.Workload
		wantDone bool
		wantErr  bool
	}{
		{"restart no, exit 0", engine.Workload{State: engine.StateExited, Labels: once}, true, false},
		{"restart no, exit 1", engine.Workload{State: engine.StateExited, ExitCode: 1, Labels: once}, true, true},
		{"restarts, exit 0", engine.Workload{State: engine.StateExited}, true, true},
		{"restart no, running", engine.Workload{State: engine.StateRunning, Labels: once}, false, false},
	}
	for _, tt := range tests {
		var since time.Time
		done, err := readyNow(tt.ci, &since)
		if done != tt.wantDone || (err != nil) != tt.wantErr {
			t.Errorf("%s: readyNow = %v, %v; want done %v, error %v", tt.name, done, err, tt.wantDone, tt.wantErr)
		}
	}
}

func TestEngineRestart_Policies_AsTheEngineTakesThem(t *testing.T) {
	t.Parallel()
	tests := []struct {
		policy string
		want   engine.Restart
	}{
		{"", engine.Restart{}},
		{"unless-stopped", engine.Restart{}},
		{"no", engine.Restart{Policy: engine.RestartNo}},
		{"always", engine.Restart{Policy: engine.RestartAlways}},
		{"on-failure", engine.Restart{Policy: engine.RestartOnFailure}},
		{"on-failure:5", engine.Restart{Policy: engine.RestartOnFailure, MaxRetries: 5}},
		{"sometimes", engine.Restart{}},
	}
	for _, tt := range tests {
		if got := engineRestart(tt.policy); got != tt.want {
			t.Errorf("engineRestart(%q) = %+v, want %+v", tt.policy, got, tt.want)
		}
	}
}
