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

func TestHostReaching_Spec_NamesWhatReachesTheMachine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		s    wire.ServiceSpec
		want []string
	}{
		{"ordinary", wire.ServiceSpec{Project: "demo", Binds: []string{"dx_demo_data:/var/lib/data"},
			Run:           &wire.RunOptions{CapAdd: []string{"IPC_LOCK", "cap_sys_nice"}, SecurityOpt: []string{"no-new-privileges:true"}},
			VolumeOptions: map[string]wire.VolumeOptions{"dx_demo_tmp": {DriverOpts: map[string]string{"type": "tmpfs", "device": "tmpfs", "o": "size=64m"}}}}, nil},
		{"privileged", wire.ServiceSpec{Run: &wire.RunOptions{Privileged: true}}, []string{"sets privileged"}},
		{"risky caps", wire.ServiceSpec{Run: &wire.RunOptions{CapAdd: []string{"NET_ADMIN", "CHOWN", "CAP_SYS_ADMIN", "ALL"}}},
			[]string{"adds capabilities NET_ADMIN, SYS_ADMIN, ALL"}},
		{"devices", wire.ServiceSpec{Run: &wire.RunOptions{Devices: []string{"/dev/fuse:/dev/fuse:rwm"}}}, []string{"maps devices /dev/fuse:/dev/fuse:rwm"}},
		{"seccomp", wire.ServiceSpec{Run: &wire.RunOptions{SecurityOpt: []string{"seccomp=unconfined", "apparmor:unconfined", "no-new-privileges"}}},
			[]string{"sets security_opt seccomp=unconfined, apparmor:unconfined"}},
		{"host network", wire.ServiceSpec{NetworkMode: "host"}, []string{"uses network_mode: host"}},
		{"no network is fine", wire.ServiceSpec{NetworkMode: "none"}, nil},
		{"docker socket", wire.ServiceSpec{Project: "demo", Binds: []string{"/var/run/docker.sock:/var/run/docker.sock"}},
			[]string{"mounts the Docker socket (/var/run/docker.sock)"}},
		{"rootless socket", wire.ServiceSpec{Project: "demo", Binds: []string{"/run/user/1000/docker.sock:/d.sock"}},
			[]string{"mounts the Docker socket (/run/user/1000/docker.sock)"}},
		{"host path", wire.ServiceSpec{Project: "demo", Binds: []string{"/:/host:ro"}}, []string{"mounts the machine's /"}},
		{"other owner's volume", wire.ServiceSpec{Project: "demo", Binds: []string{"dx_1a2b3c4d5e6f.demo_data:/d"}},
			[]string{"mounts volume dx_1a2b3c4d5e6f.demo_data, which isn't this project's"}},
		{"bind volume", wire.ServiceSpec{Project: "demo", Binds: []string{"dx_demo_etc:/etc2"},
			VolumeOptions: map[string]wire.VolumeOptions{"dx_demo_etc": {DriverOpts: map[string]string{"type": "none", "o": "bind", "device": "/etc"}}}},
			[]string{"makes volume dx_demo_etc with driver_opts device: /etc, o: bind, type: none"}},
		{"plugin driver", wire.ServiceSpec{Project: "demo", VolumeOptions: map[string]wire.VolumeOptions{"dx_demo_x": {Driver: "rexray"}}},
			[]string{"makes volume dx_demo_x with driver rexray"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := hostReaching(tt.s); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("hostReaching = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHandler_HostReachingRun_AsksForHost(t *testing.T) {
	tests := []struct {
		name    string
		method  string
		params  any
		refused bool
		wantErr string
	}{
		{"privileged refused", wire.MRunService,
			wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", Run: &wire.RunOptions{Privileged: true, WorkingDir: "/w"}}, true,
			"api sets privileged, which reaches this machine itself: only the team's owners and admins, or someone an admin grants host on this machine, may run that here"},
		{"socket refused", wire.MRunService,
			wire.ServiceSpec{Project: "demo", Service: "ci", Image: "x", Binds: []string{"/var/run/docker.sock:/var/run/docker.sock"}}, true,
			"ci mounts the Docker socket (/var/run/docker.sock), which reaches this machine itself"},
		{"shared server refused", wire.MUseShared,
			wire.SharedParams{Spec: wire.ServiceSpec{Project: "demo", Service: "db", Image: "postgres", Pull: true, NetworkMode: "host"}, Engine: "postgres"}, true,
			"db uses network_mode: host, which reaches this machine itself"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, d := newFakeDocker(t)
			a := &asker{refuse: func(op Op) bool { return tt.refused && op.Capability == policy.Host }}
			r := New(d, "box", nil, Options{Owned: true, ReadyTimeout: 5 * time.Second,
				OwnerOf: func(*tunnel.Peer) string { return alice }, Authorize: a.authorize})
			dev, _ := link(t, r)
			err := dev.Call(context.Background(), tt.method, tt.params, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			got := a.take()
			if len(got) != 2 || got[0].Capability != policy.Run || got[1].Capability != policy.Host {
				t.Errorf("asked %+v, want run then host", got)
			}
		})
	}
}

func TestHandler_HostReachingRun_HostHolderRuns(t *testing.T) {
	f, d := newFakeDocker(t)
	a := &asker{refuse: func(Op) bool { return false }}
	r := New(d, "box", nil, Options{Owned: true, ReadyTimeout: 5 * time.Second,
		OwnerOf: func(*tunnel.Peer) string { return alice }, Authorize: a.authorize})
	dev, _ := link(t, r)
	spec := wire.ServiceSpec{Project: "demo", Service: "api", Image: "x", Pull: true, Run: &wire.RunOptions{Privileged: true}}
	if err := dev.Call(context.Background(), wire.MRunService, spec, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.created) != 1 {
		t.Fatalf("created %+v, want one container", f.created)
	}
}
