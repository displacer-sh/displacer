package node

import (
	"context"
	"slices"
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestRemoveService_Container_StopsFirstOnlyIfItWritesAVolume(t *testing.T) {
	tests := []struct {
		name     string
		exists   bool
		running  bool
		volumes  []string
		wantStop bool
	}{
		{"running with a volume", true, true, []string{"demo_pgdata"}, true},
		{"running without a volume", true, true, nil, false},
		{"stopped with a volume", true, false, []string{"demo_pgdata"}, false},
		{"missing", false, false, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			r := New(d, "box", nil, Options{})
			name := r.containerName("demo", "db", "service")
			if tt.exists {
				f.add(name, r.labels("demo", "db", "service"), tt.running)
				f.containers[name].volumes = tt.volumes
			}
			if err := r.RemoveService(context.Background(), wire.Ref{Project: "demo", Service: "db"}); err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(f.stops, name); got != tt.wantStop {
				t.Errorf("stopped %v, want %v (stops %v)", got, tt.wantStop, f.stops)
			}
			if _, ok := f.containers[name]; ok {
				t.Error("container is still there")
			}
		})
	}
}

func TestTeardown_ServiceWithVolume_StoppedBeforeRemoval(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{})
	db, api, px := r.containerName("demo", "db", "service"), r.containerName("demo", "api", "service"),
		r.containerName("demo", "db", "proxy")
	f.add(db, r.labels("demo", "db", "service"), true)
	f.containers[db].volumes = []string{"demo_pgdata"}
	f.add(api, r.labels("demo", "api", "service"), true)
	f.add(px, r.labels("demo", "db", "proxy"), true)
	if err := r.Teardown(context.Background(), "demo"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.stops, []string{db}) {
		t.Errorf("stops %v, want only %s", f.stops, db)
	}
	if len(f.containers) != 0 {
		t.Errorf("left %d containers", len(f.containers))
	}
}

func TestRunService_ReplacesContainerWithVolume_StopsOldFirst(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
	name := r.containerName("demo", "db", "service")
	f.add(name, r.labels("demo", "db", "service"), true)
	f.containers[name].volumes = []string{"demo_pgdata"}
	spec := wire.ServiceSpec{Project: "demo", Service: "db", Image: "x"}
	if err := r.RunService(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.stops, []string{name}) || len(f.created) != 1 {
		t.Errorf("stops %v, created %d; want the old one stopped, then one created", f.stops, len(f.created))
	}
}
