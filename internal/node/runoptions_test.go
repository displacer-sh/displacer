package node

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

func TestRunService_RunOptions_ReachTheContainer(t *testing.T) {
	f, d := newFakeDocker(t)
	r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
	spec := wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", Pull: true, Run: &wire.RunOptions{
		WorkingDir: "/src/app", CapAdd: []string{"NET_ADMIN"}, Platform: "linux/arm64", PullPolicy: wire.PullAlways,
		Labels: map[string]string{"team": "web", LabelProject: "someone-else"},
	}}
	if err := r.RunService(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if len(f.created) != 1 {
		t.Fatalf("created %+v", f.created)
	}
	c := f.created[0]
	if c.WorkingDir != "/src/app" || !reflect.DeepEqual(c.CapAdd, []string{"CAP_NET_ADMIN"}) || !strings.Contains(c.Platform, "arm64") {
		t.Errorf("created %+v, want the run options", c)
	}
	if c.Labels["team"] != "web" || c.Labels[LabelProject] != "demo" {
		t.Errorf("labels %v: want the service's own, and displacer's project label kept", c.Labels)
	}
	if len(f.pulls) != 1 || !strings.Contains(f.pulls[0].Platform, "arm64") {
		t.Errorf("pulls %+v, want one for linux/arm64", f.pulls)
	}
}

func TestRunService_PullPolicy_PullsOrRefuses(t *testing.T) {
	tests := []struct {
		name      string
		policy    string
		present   bool
		wantPulls int
		wantErr   string
	}{
		{"missing pulls what isn't here", "", false, 1, ""},
		{"missing keeps what's here", "", true, 0, ""},
		{"always pulls what's here", wire.PullAlways, true, 1, ""},
		{"never runs what's here", wire.PullNever, true, 0, ""},
		{"never refuses what isn't here", wire.PullNever, false, 0, "pull_policy is never"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, d := newFakeDocker(t)
			if tt.present {
				f.images["x"] = true
			}
			r := New(d, "box", nil, Options{ReadyTimeout: 5 * time.Second})
			spec := wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", Pull: true, Run: &wire.RunOptions{PullPolicy: tt.policy}}
			err := r.RunService(context.Background(), spec)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err %v, want %q", err, tt.wantErr)
			}
			if len(f.pulls) != tt.wantPulls {
				t.Errorf("pulls %+v, want %d", f.pulls, tt.wantPulls)
			}
		})
	}
}

func TestHandler_HostReachingRun_AsksForAdmin(t *testing.T) {
	_, d := newFakeDocker(t)
	a := &asker{refuse: func(op Op) bool { return op.Capability == AdminOnly }}
	r := New(d, "box", nil, Options{Owned: true, ReadyTimeout: 5 * time.Second,
		OwnerOf: func(*tunnel.Peer) string { return alice }, Authorize: a.authorize})
	dev, _ := link(t, r)
	ctx := context.Background()
	spec := wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", Run: &wire.RunOptions{Privileged: true, WorkingDir: "/w"}}
	err := dev.Call(ctx, wire.MRunService, spec, nil)
	if err == nil || !strings.Contains(err.Error(), "api sets privileged, which only this machine's admins may run here") {
		t.Fatalf("err = %v, want the admin refusal", err)
	}
	got := a.take()
	if len(got) != 2 || got[0].Capability != policy.Run || got[1].Capability != AdminOnly || got[1].Service != "api" {
		t.Errorf("asked %+v, want run then admin", got)
	}
}
