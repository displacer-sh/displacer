package dockerengine

import (
	"maps"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
)

func TestFromInspect_NetworkMode_PortsOnHostLoopback(t *testing.T) {
	t.Parallel()
	p80, _ := network.PortFrom(80, network.TCP)
	p53, _ := network.PortFrom(53, network.UDP)
	exposed := network.PortSet{p80: {}, p53: {}}
	for _, tc := range []struct {
		name string
		mode container.NetworkMode
		want map[int]string
	}{
		{"host", "host", map[int]string{80: "127.0.0.1:80"}},
		{"bridge, unpublished", "bridge", map[int]string{}},
		{"none", "none", map[int]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ci := container.InspectResponse{
				Config:     &container.Config{ExposedPorts: exposed},
				HostConfig: &container.HostConfig{NetworkMode: tc.mode},
			}
			if got := fromInspect(ci).Ports; !maps.Equal(got, tc.want) {
				t.Errorf("ports = %v, want %v", got, tc.want)
			}
		})
	}
}
