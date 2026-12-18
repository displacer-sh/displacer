package node

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// oneReplicaEngine is an engine that runs one container per service, as
// Kubernetes's does.
type oneReplicaEngine struct{ engine.Engine }

func (e oneReplicaEngine) Caps() engine.Caps {
	c := e.Engine.Caps()
	c.Unsupported = append(c.Unsupported, unsupportedReplicas)
	return c
}

func TestRunService_Replicas_ASetBehindOneName(t *testing.T) {
	aliases := []string{"app-worker-1", "app-worker-2", "app-worker-3"}
	tests := []struct {
		name       string
		spec       wire.ServiceSpec
		oneOnly    bool // the engine runs one per service
		wantNames  []string
		wantAlias3 []string // the third container's aliases
	}{
		{"one", wire.ServiceSpec{Service: "worker"}, false, []string{"dx_app_box_worker"}, nil},
		{"three", wire.ServiceSpec{Service: "worker", Replicas: 3, ReplicaAliases: aliases}, false,
			[]string{"dx_app_box_worker", "dx_app_box_worker.2", "dx_app_box_worker.3"}, []string{"worker", "app-worker-3"}},
		{"three, no names of their own", wire.ServiceSpec{Service: "worker", Replicas: 3}, false,
			[]string{"dx_app_box_worker", "dx_app_box_worker.2", "dx_app_box_worker.3"}, []string{"worker"}},
		{"a job runs once", wire.ServiceSpec{Service: "worker", Replicas: 3, Job: true}, false, []string{"dx_app_box_worker"}, nil},
		{"an engine that runs one", wire.ServiceSpec{Service: "worker", Replicas: 3, ReplicaAliases: aliases}, true, []string{"dx_app_box_worker"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			var e engine.Engine = d
			if tt.oneOnly {
				e = oneReplicaEngine{d}
			}
			r := New(e, "box", nil, Options{ReadyTimeout: 5 * time.Second})
			spec := tt.spec
			spec.Project, spec.Image = "app", "img"
			if err := r.RunService(context.Background(), spec); err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, c := range f.created {
				names = append(names, c.Name)
			}
			if !slices.Equal(names, tt.wantNames) {
				t.Fatalf("created %q, want %q", names, tt.wantNames)
			}
			if tt.wantAlias3 != nil && !slices.Equal(f.created[2].Aliases, tt.wantAlias3) {
				t.Errorf("third's aliases %q, want %q", f.created[2].Aliases, tt.wantAlias3)
			}
			var got []wire.ContainerState
			got, err := r.Status(context.Background(), "app")
			if err != nil || len(got) != 1 {
				t.Fatalf("status %+v, %v: want one row for the set", got, err)
			}
			want := len(tt.wantNames)
			if want == 1 {
				want = 0 // a service that runs one says nothing of replicas
			}
			if got[0].Replicas != want || got[0].Ready != want {
				t.Errorf("status %d/%d ready, want %d/%d", got[0].Ready, got[0].Replicas, want, want)
			}
		})
	}
}

func TestRunService_FewerReplicas_RemovesTheRest(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
	ctx := context.Background()
	for _, n := range []int{3, 2} {
		if err := r.RunService(ctx, wire.ServiceSpec{Project: "app", Service: "web", Image: "img", Replicas: n}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := f.containers["dx_app_box_web.3"]; ok || len(f.containers) != 2 {
		t.Errorf("containers %v, want web and web.2", slices.Sorted(maps.Keys(f.containers)))
	}
	if err := r.RemoveService(ctx, wire.Ref{Project: "app", Service: "web"}); err != nil {
		t.Fatal(err)
	}
	if len(f.containers) != 0 {
		t.Errorf("after remove: %v, want none", slices.Sorted(maps.Keys(f.containers)))
	}
}

func TestStatus_ReplicasNotAllReady_CountsAndShowsARunningOne(t *testing.T) {
	tests := []struct {
		name      string
		running   []bool // replica 1, 2, 3
		wantReady int
		wantState string
	}{
		{"all", []bool{true, true, true}, 3, "running"},
		{"the first one down", []bool{false, true, true}, 2, "running"},
		{"all asleep", []bool{false, false, false}, 0, StateAsleep},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			r := New(d, "box", nil, Options{})
			for i, on := range tt.running {
				labels := r.labels("app", "web", "service")
				labels[LabelReplica], labels[LabelReplicas] = string(rune('1'+i)), "3"
				f.add(replicaName("dx_app_box_web", i+1), labels, on)
			}
			got, err := r.Status(context.Background(), "app")
			if err != nil || len(got) != 1 {
				t.Fatalf("status %+v, %v", got, err)
			}
			if got[0].Replicas != 3 || got[0].Ready != tt.wantReady || got[0].State != tt.wantState {
				t.Errorf("row %+v, want %s with %d/3 ready", got[0], tt.wantState, tt.wantReady)
			}
		})
	}
}

func TestPickReplicas_InTurnOrAsked(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{})
	labels := map[string]string{LabelReplicas: "3"}
	for i := 1; i <= 3; i++ {
		f.add(replicaName("dx_app_box_web", i), labels, i != 2) // the second is down
	}
	ctx := context.Background()
	first := func(want int) string {
		ws, err := r.pickReplicas(ctx, "dx_app_box_web", labels, want)
		if err != nil || len(ws) == 0 {
			t.Fatalf("pick: %v, %v", ws, err)
		}
		return ws[0].Name
	}
	var turns []string
	for range 3 {
		turns = append(turns, first(0))
	}
	if want := []string{"dx_app_box_web", "dx_app_box_web.3", "dx_app_box_web.3"}; !slices.Equal(turns, want) {
		t.Errorf("in turn %q, want %q (the down one skipped)", turns, want)
	}
	if got := first(3); got != "dx_app_box_web.3" {
		t.Errorf("asked for 3, got %s", got)
	}
	if got := first(7); got == "" { // no such replica: any of them
		t.Error("asked for one that isn't there: got none")
	}
}

func TestWaitAny_OneReady_EnoughUnlessAllFail(t *testing.T) {
	bad := errors.New("keeps restarting")
	tests := []struct {
		name    string
		results map[string]error
		wantErr bool
	}{
		{"one", map[string]error{"a": nil}, false},
		{"one of three crash-loops", map[string]error{"a": bad, "b": nil, "c": nil}, false},
		{"all fail", map[string]error{"a": bad, "b": bad, "c": bad}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := New(nil, "box", nil, Options{})
			ids := slices.Sorted(maps.Keys(tt.results))
			err := r.waitAny(context.Background(), ids, func(_ context.Context, id string) error { return tt.results[id] })
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want error %v", err, tt.wantErr)
			}
			if err != nil && (!errors.Is(err, bad) || !strings.Contains(err.Error(), "none of its other 2 replicas")) {
				t.Errorf("err = %v, want the first failure and the count", err)
			}
		})
	}
}

func TestPutToSleep_Replicas_StopsTheSet(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{IdleSleep: time.Minute})
	for i := 1; i <= 3; i++ {
		labels := r.labels("app", "web", "service")
		labels[LabelReplica], labels[LabelReplicas], labels[LabelPorts] = string(rune('0'+i)), "3", "80"
		f.add(replicaName("dx_app_box_web", i), labels, true)
	}
	ctx := context.Background()
	now := time.Now()
	r.sleep.touch("dx_app_box_web", now.Add(-time.Hour))
	if err := r.sleepIdle(ctx, now); err != nil {
		t.Fatal(err)
	}
	slices.Sort(f.stops)
	if want := []string{"dx_app_box_web", "dx_app_box_web.2", "dx_app_box_web.3"}; !slices.Equal(f.stops, want) {
		t.Fatalf("stopped %q, want %q", f.stops, want)
	}
	ci, err := d.Inspect(ctx, "dx_app_box_web")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.start(ctx, "app", "web", ci); err != nil {
		t.Fatal(err)
	}
	for n, c := range f.containers {
		if !c.running {
			t.Errorf("%s still asleep after the wake", n)
		}
	}
}
