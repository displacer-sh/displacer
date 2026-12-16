package dockerapi

import (
	"reflect"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"

	"displacer.sh/displacer/internal/engine"
)

func TestApplyOptions_ComposeSettings_OnConfigAndHostConfig(t *testing.T) {
	t.Parallel()
	yes := true
	for _, tc := range []struct {
		name  string
		o     engine.Options
		check func(*container.Config, *container.HostConfig) bool
	}{
		{"none", engine.Options{}, func(c *container.Config, h *container.HostConfig) bool {
			return c.WorkingDir == "" && c.StopTimeout == nil && h.Tmpfs == nil && h.Init == nil && h.Sysctls == nil
		}},
		{"working_dir and hostname", engine.Options{WorkingDir: "/src", Hostname: "box"}, func(c *container.Config, _ *container.HostConfig) bool {
			return c.WorkingDir == "/src" && c.Hostname == "box"
		}},
		{"tty and stdin", engine.Options{Tty: true, StdinOpen: true}, func(c *container.Config, _ *container.HostConfig) bool {
			return c.Tty && c.OpenStdin
		}},
		{"stop", engine.Options{StopSignal: "SIGINT", StopGracePeriod: 30 * time.Second}, func(c *container.Config, _ *container.HostConfig) bool {
			return c.StopSignal == "SIGINT" && c.StopTimeout != nil && *c.StopTimeout == 30
		}},
		{"caps and privileged", engine.Options{CapAdd: []string{"NET_ADMIN"}, CapDrop: []string{"ALL"}, Privileged: true, ReadOnly: true}, func(_ *container.Config, h *container.HostConfig) bool {
			return reflect.DeepEqual(h.CapAdd, []string{"NET_ADMIN"}) && reflect.DeepEqual(h.CapDrop, []string{"ALL"}) && h.Privileged && h.ReadonlyRootfs
		}},
		{"hosts, security, sysctls", engine.Options{ExtraHosts: []string{"a:10.0.0.1"}, SecurityOpt: []string{"no-new-privileges"}, Sysctls: map[string]string{"net.core.somaxconn": "1024"}}, func(_ *container.Config, h *container.HostConfig) bool {
			return reflect.DeepEqual(h.ExtraHosts, []string{"a:10.0.0.1"}) && h.SecurityOpt[0] == "no-new-privileges" && h.Sysctls["net.core.somaxconn"] == "1024"
		}},
		{"tmpfs and shm", engine.Options{Tmpfs: []string{"/run", "/tmp:size=64m,mode=1777"}, ShmSize: 1 << 28}, func(_ *container.Config, h *container.HostConfig) bool {
			return reflect.DeepEqual(h.Tmpfs, map[string]string{"/run": "", "/tmp": "size=64m,mode=1777"}) && h.ShmSize == 1<<28
		}},
		{"init", engine.Options{Init: &yes}, func(_ *container.Config, h *container.HostConfig) bool { return h.Init != nil && *h.Init }},
		{"devices", engine.Options{Devices: []string{"/dev/fuse", "/dev/sda:/dev/xvda:r"}}, func(_ *container.Config, h *container.HostConfig) bool {
			return reflect.DeepEqual(h.Devices, []container.DeviceMapping{
				{PathOnHost: "/dev/fuse", PathInContainer: "/dev/fuse", CgroupPermissions: "rwm"},
				{PathOnHost: "/dev/sda", PathInContainer: "/dev/xvda", CgroupPermissions: "r"}})
		}},
		{"ulimits", engine.Options{Ulimits: []string{"nofile=1024:2048", "nproc=512"}}, func(_ *container.Config, h *container.HostConfig) bool {
			u := h.Ulimits
			return len(u) == 2 && u[0].Name == "nofile" && u[0].Soft == 1024 && u[0].Hard == 2048 && u[1].Soft == 512 && u[1].Hard == 512
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, hc := &container.Config{Labels: map[string]string{}}, &container.HostConfig{}
			if err := applyOptions(tc.o, cfg, hc); err != nil {
				t.Fatal(err)
			}
			if !tc.check(cfg, hc) {
				t.Errorf("config %+v, host config %+v", cfg, hc)
			}
		})
	}
}

func TestApplyOptions_Malformed_Refused(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]engine.Options{
		"ulimit": {Ulimits: []string{"nofile"}},
		"device": {Devices: []string{"a:b:c:d"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if err := applyOptions(o, &container.Config{}, &container.HostConfig{}); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestPlatformOf_Forms_Parsed(t *testing.T) {
	t.Parallel()
	if p, err := platformOf(""); p != nil || err != nil {
		t.Errorf("empty = %v, %v", p, err)
	}
	p, err := platformOf("linux/arm64/v8")
	if err != nil || p.OS != "linux" || p.Architecture != "arm64" {
		t.Errorf("linux/arm64/v8 = %+v, %v", p, err)
	}
	if _, err := platformOf("linux/"); err == nil {
		t.Error("linux/: expected an error")
	}
}

func TestBuildOptions_ArgsAndTarget_AsDockerTakesThem(t *testing.T) {
	t.Parallel()
	o := buildOptions(engine.Build{Tag: "t:dev", Dockerfile: "Dockerfile.dev", Push: "ignored", Args: map[string]string{"A": "one", "B": ""}, Target: "dev"})
	if o.Target != "dev" || o.Dockerfile != "Dockerfile.dev" || !reflect.DeepEqual(o.Tags, []string{"t:dev"}) || len(o.BuildArgs) != 2 ||
		*o.BuildArgs["A"] != "one" || *o.BuildArgs["B"] != "" {
		t.Errorf("options = %+v", o)
	}
	if plain := buildOptions(engine.Build{Tag: "t"}); plain.BuildArgs != nil || plain.Target != "" {
		t.Errorf("plain build = %+v", plain)
	}
}
