package node

import (
	"context"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestRunService_Job_RunsOnceAndWaitsForExit(t *testing.T) {
	tests := []struct {
		name    string
		exit    int
		wantErr string
		wantSt  string
	}{
		{"exit 0 is done", 0, "", StateDone},
		{"exit 1 fails the start", 1, "exited with code 1", "exited"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			f.jobExit = tt.exit
			r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
			spec := wire.ServiceSpec{Project: "demo", Service: "init", Image: "busybox", Job: true}
			err := r.RunService(context.Background(), spec)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err %v, want %q", err, tt.wantErr)
			}
			if len(f.created) != 1 || f.created[0].Restart != "no" || !isJob(f.created[0].Labels) {
				t.Fatalf("created %+v, want one job with restart no", f.created)
			}
			st, err := r.Status(context.Background(), "demo")
			if err != nil || len(st) != 1 || st[0].State != tt.wantSt {
				t.Fatalf("status %+v, %v; want state %s", st, err, tt.wantSt)
			}
		})
	}
}

func TestRunService_Service_RestartsUnlessStopped(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
	if err := r.RunService(context.Background(), wire.ServiceSpec{Project: "demo", Service: "api", Image: "x"}); err != nil {
		t.Fatal(err)
	}
	if len(f.created) != 1 || f.created[0].Restart != "unless-stopped" || isJob(f.created[0].Labels) {
		t.Fatalf("created %+v", f.created)
	}
}

func TestEnsureAwake_FinishedJob_NotRunAgain(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
	ctx := context.Background()
	if err := r.RunService(ctx, wire.ServiceSpec{Project: "demo", Service: "init", Image: "busybox", Job: true}); err != nil {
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
		t.Error("waking api ran its finished job again")
	}
}

func TestDecide_Job_NeverPutToSleep(t *testing.T) {
	ss := []sleeper{
		{name: "db", project: "p", service: "db", awake: false, idle: true, ports: true},
		{name: "migrate", project: "p", service: "migrate", awake: true, idle: true, job: true, deps: []string{"db"}},
	}
	if got := decide(ss); len(got) != 0 {
		t.Errorf("decide picked %+v, want nothing", got)
	}
}
