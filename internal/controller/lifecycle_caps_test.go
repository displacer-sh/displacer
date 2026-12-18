package controller

import (
	"strings"
	"testing"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

func TestCanRun_EngineCaps_RefusesWhatItCantRun(t *testing.T) {
	t.Parallel()
	cluster := wire.Caps{Engine: "kubernetes", Build: true, VolumeMoves: true}
	tests := []struct {
		name string
		svc  compose.Service
		caps wire.Caps
		want string // in the error; "" for none
	}{
		{"registry image on docker", compose.Service{Image: "postgres"}, wire.DockerCaps, ""},
		{"registry image on a cluster", compose.Service{Image: "postgres"}, cluster, ""},
		{"built on a cluster", compose.Service{Build: &compose.Build{}}, cluster, "runs only images from a registry"},
		{"built where nothing builds", compose.Service{Build: &compose.Build{}}, wire.Caps{Engine: "x", LocalImages: true}, "builds there"},
		{"named volume, no moves", compose.Service{Volumes: []compose.Volume{{}}}, wire.Caps{Engine: "x"}, "named volumes"},
		{"bind on a cluster", compose.Service{Volumes: []compose.Volume{{Bind: true}}}, cluster, "bind-mounts"},
		{"devices on a cluster", compose.Service{Image: "x", Run: &wire.RunOptions{WorkingDir: "/w", Devices: []string{"/dev/fuse"}}},
			wire.Caps{Engine: "kubernetes", Unsupported: []string{"devices", "init"}}, "sets devices, which kubernetes can't apply"},
		{"working_dir on a cluster", compose.Service{Image: "x", Run: &wire.RunOptions{WorkingDir: "/w"}},
			wire.Caps{Engine: "kubernetes", Unsupported: []string{"devices", "init"}}, ""},
		{"network of a service on a cluster", compose.Service{Image: "x", NetworkOf: "server"},
			wire.Caps{Engine: "kubernetes", Unsupported: []string{"network_mode"}}, "shares server's network"},
		{"network of a service on docker", compose.Service{Image: "x", NetworkOf: "server"}, wire.DockerCaps, ""},
		{"host network on a cluster", compose.Service{Image: "x", NetworkMode: compose.NetworkHost},
			wire.Caps{Engine: "kubernetes", Unsupported: []string{"network_mode"}}, "runs with network_mode host"},
		{"host network on docker", compose.Service{Image: "x", NetworkMode: compose.NetworkHost}, wire.DockerCaps, ""},
		{"devices on docker", compose.Service{Image: "x", Run: &wire.RunOptions{Devices: []string{"/dev/fuse"}}}, wire.DockerCaps, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := canRun(&tt.svc, "api", "k8s", tt.caps)
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("refused: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}
