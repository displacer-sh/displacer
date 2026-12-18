package compose

import (
	"maps"
	"strings"
	"testing"
)

func TestLoad_VolumeDefs_MadeTiedAndWarned(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		volume   string // the top-level definition of volume vol
		driver   string
		opts     map[string]string
		labels   map[string]string
		tmpfs    bool
		tied     string // a substring of Tied; "" for none
		warnings []string
	}{
		{"plain", `{}`, "", nil, nil, false, "", nil},
		{"tmpfs", `{driver_opts: {type: tmpfs, device: tmpfs}}`, "", map[string]string{"type": "tmpfs", "device": "tmpfs"}, nil, true, "", nil},
		{"tmpfs with options", `{driver: local, driver_opts: {type: tmpfs, device: tmpfs, o: "size=64m,uid=1000"}}`, "local",
			map[string]string{"type": "tmpfs", "device": "tmpfs", "o": "size=64m,uid=1000"}, nil, true, "", nil},
		{"host path", `{driver_opts: {type: none, o: bind, device: /srv/data}}`, "", map[string]string{"type": "none", "o": "bind", "device": "/srv/data"}, nil, false,
			"a host path on this machine", nil},
		{"nfs", `{driver_opts: {type: nfs, o: "addr=10.0.0.2,rw", device: ":/export"}}`, "", map[string]string{"type": "nfs", "o": "addr=10.0.0.2,rw", "device": ":/export"}, nil, false,
			"outside Docker (driver_opts type: nfs)", nil},
		{"plugin", `{driver: rexray/ebs}`, "rexray/ebs", nil, nil, false, "from volume driver rexray/ebs", nil},
		{"labels", `{labels: {team: core}}`, "", nil, map[string]string{"team": "core"}, false, "", nil},
		{"external", `{external: true}`, "", nil, nil, false, "", []string{"volume vol: external is not applied"}},
		{"named", `{name: shared-data}`, "", nil, nil, false, "", []string{"volume vol: name is not applied"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p := load(t, `
services:
  app:
    image: busybox
    volumes: ["vol:/data", "./src:/src"]
  worker:
    image: busybox
    volumes: ["vol:/data"]
volumes:
  vol: `+tt.volume+`
`)
			got := p.Services["worker"].Volumes[0].Made
			if got.Driver != tt.driver || !maps.Equal(got.DriverOpts, tt.opts) || !maps.Equal(got.Labels, tt.labels) {
				t.Errorf("Made = %+v", got)
			}
			if got.Tmpfs() != tt.tmpfs {
				t.Errorf("Tmpfs() = %v, want %v", got.Tmpfs(), tt.tmpfs)
			}
			if bind := p.Services["app"].Volumes[1]; !bind.Made.Zero() {
				t.Errorf("bind mount Made = %+v", bind.Made)
			}
			tied := p.Services["worker"].Tied()
			if tt.tied == "" && tied != "" || !strings.Contains(tied, tt.tied) {
				t.Errorf("Tied() = %q, want %q", tied, tt.tied)
			}
			if !strings.HasPrefix(p.Services["app"].Tied(), "bind-mounts host paths") {
				t.Errorf("app Tied() = %q", p.Services["app"].Tied())
			}
			var warns []string
			for _, w := range p.Warnings() {
				if strings.Contains(w, "volume vol:") {
					warns = append(warns, w)
				}
			}
			if len(warns) != len(tt.warnings) {
				t.Fatalf("warnings = %q, want %q", warns, tt.warnings)
			}
			for i, w := range tt.warnings {
				if !strings.HasPrefix(warns[i], "service app: "+w) {
					t.Errorf("warning %q, want %q on app only", warns[i], w)
				}
			}
		})
	}
}
