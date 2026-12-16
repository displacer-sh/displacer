package daemon

import (
	"testing"
	"time"

	"displacer.sh/displacer/internal/wire"
)

func TestPlatformHost_Platforms_MarkKey(t *testing.T) {
	tests := []struct {
		name string
		p    *wire.Platform
		want string
	}{
		{"older agent", nil, ""},
		{"droplet", &wire.Platform{Engine: "docker", Provider: "digitalocean", VM: true}, "digitalocean"},
		{"doks", &wire.Platform{Engine: "kubernetes", Provider: "digitalocean"}, "digitalocean"},
		{"k3s", &wire.Platform{Engine: "kubernetes"}, "kubernetes"},
		{"own server", &wire.Platform{Engine: "docker"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := platformHost(tt.p); got != tt.want {
				t.Errorf("platformHost = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHostOf_NoTeam_FromStats(t *testing.T) {
	d := &Daemon{stats: newStatsBook(0)}
	d.stats.record(time.Time{}, []string{"k8s"},
		[]machineSample{{s: wire.MachineStats{Platform: &wire.Platform{Engine: "kubernetes", Provider: "digitalocean"}}}}, nil, nil)
	if got := d.HostOf("k8s"); got != "digitalocean" {
		t.Errorf("HostOf = %q, want digitalocean", got)
	}
	if got := d.HostOf("other"); got != "" {
		t.Errorf("HostOf(other) = %q, want empty", got)
	}
}
