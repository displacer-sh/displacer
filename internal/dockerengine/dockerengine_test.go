package dockerengine

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"

	"displacer.sh/displacer/internal/engine"
)

func TestFromInspect_Container_IsWorkload(t *testing.T) {
	t.Parallel()
	p5432, _ := network.PortFrom(5432, network.TCP)
	p53, _ := network.PortFrom(53, network.UDP)
	ip := netip.MustParseAddr("172.18.0.2")
	ci := container.InspectResponse{
		ID: "abc", Name: "/dx_proj_devbox_db", Image: "sha256:1",
		Config: &container.Config{Image: "postgres:17", Labels: map[string]string{"io.displacer.service": "db"}},
		State:  &container.State{Status: container.StateExited, ExitCode: 3, Health: &container.Health{Status: container.Healthy}},
		NetworkSettings: &container.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{"dx_proj_devbox": {IPAddress: ip}},
			Ports: network.PortMap{
				p5432: {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: "49153"}},
				p53:   {{HostPort: "49154"}},
			},
		},
	}
	w := fromInspect(ci)
	if w.Name != "dx_proj_devbox_db" || w.Image != "postgres:17" || w.ImageID != "sha256:1" || w.Labels["io.displacer.service"] != "db" {
		t.Fatalf("workload = %+v", w)
	}
	if w.State != engine.StateExited || !w.Stopped() || w.Running() || w.ExitCode != 3 || w.Health != engine.HealthHealthy {
		t.Fatalf("state = %+v", w)
	}
	if len(w.IPs) != 1 || w.IPs[0] != ip {
		t.Fatalf("IPs = %v", w.IPs)
	}
	if len(w.Ports) != 1 || w.Ports[5432] != "127.0.0.1:49153" {
		t.Fatalf("ports = %v", w.Ports)
	}
}

func TestFromInspect_Mounts_WritableVolumes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mounts []container.MountPoint
		want   []string
	}{
		{"none", nil, nil},
		{"volume", []container.MountPoint{{Type: mount.TypeVolume, Name: "dx_data", RW: true}}, []string{"dx_data"}},
		{"read-only volume", []container.MountPoint{{Type: mount.TypeVolume, Name: "dx_conf"}}, nil},
		{"bind and tmpfs", []container.MountPoint{{Type: mount.TypeBind, Source: "/src", RW: true}, {Type: mount.TypeTmpfs, RW: true}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := fromInspect(container.InspectResponse{Mounts: tt.mounts})
			if !slices.Equal(w.Volumes, tt.want) {
				t.Fatalf("Volumes = %v, want %v", w.Volumes, tt.want)
			}
		})
	}
}

func TestFromSummary_NoName_Empty(t *testing.T) {
	t.Parallel()
	w := fromSummary(container.Summary{ID: "x", State: container.StateRunning})
	if w.Name != "" || !w.Running() {
		t.Fatalf("workload = %+v", w)
	}
	w = fromSummary(container.Summary{Names: []string{"/a"}})
	if w.Name != "a" {
		t.Fatalf("name = %q", w.Name)
	}
}

func TestCaps_Docker_DoesEverything(t *testing.T) {
	t.Parallel()
	c := (&Engine{}).Caps()
	if !c.BindMounts || !c.Build || !c.LocalImages || !c.VolumeMoves {
		t.Fatalf("caps = %+v", c)
	}
}
