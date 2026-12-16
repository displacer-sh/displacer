package dockerapi

import (
	"fmt"
	"strings"

	"github.com/containerd/platforms"
	"github.com/docker/go-units"
	"github.com/moby/moby/api/types/container"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"displacer.sh/displacer/internal/engine"
)

// applyOptions sets a spec's compose options on the container's config
// and host config. The node has already put the service's own labels in
// with displacer's.
func applyOptions(o engine.Options, cfg *container.Config, hc *container.HostConfig) error {
	cfg.WorkingDir, cfg.Hostname = o.WorkingDir, o.Hostname
	cfg.Tty, cfg.OpenStdin = o.Tty, o.StdinOpen
	cfg.StopSignal = o.StopSignal
	if o.StopGracePeriod > 0 {
		secs := int(o.StopGracePeriod.Seconds())
		cfg.StopTimeout = &secs
	}
	hc.CapAdd, hc.CapDrop = o.CapAdd, o.CapDrop
	hc.Privileged, hc.ReadonlyRootfs = o.Privileged, o.ReadOnly
	hc.ExtraHosts, hc.SecurityOpt = o.ExtraHosts, o.SecurityOpt
	hc.ShmSize, hc.Init = o.ShmSize, o.Init
	if len(o.Sysctls) > 0 {
		hc.Sysctls = o.Sysctls
	}
	if len(o.Tmpfs) > 0 {
		hc.Tmpfs = map[string]string{}
		for _, t := range o.Tmpfs {
			path, opts, _ := strings.Cut(t, ":")
			hc.Tmpfs[path] = opts
		}
	}
	for _, d := range o.Devices {
		dm, err := deviceMapping(d)
		if err != nil {
			return err
		}
		hc.Devices = append(hc.Devices, dm)
	}
	for _, u := range o.Ulimits {
		ul, err := units.ParseUlimit(u)
		if err != nil {
			return fmt.Errorf("ulimit %q: %w", u, err)
		}
		hc.Ulimits = append(hc.Ulimits, ul)
	}
	return nil
}

// deviceMapping parses "host[:container[:permissions]]".
func deviceMapping(d string) (container.DeviceMapping, error) {
	parts := strings.Split(d, ":")
	if len(parts) > 3 || parts[0] == "" {
		return container.DeviceMapping{}, fmt.Errorf("device %q: want host[:container[:permissions]]", d)
	}
	dm := container.DeviceMapping{PathOnHost: parts[0], PathInContainer: parts[0], CgroupPermissions: "rwm"}
	if len(parts) > 1 && parts[1] != "" {
		dm.PathInContainer = parts[1]
	}
	if len(parts) > 2 && parts[2] != "" {
		dm.CgroupPermissions = parts[2]
	}
	return dm, nil
}

// platformOf parses "os/arch[/variant]"; "" is nil, the engine's own.
func platformOf(p string) (*ocispec.Platform, error) {
	if p == "" {
		return nil, nil
	}
	pl, err := platforms.Parse(p)
	if err != nil {
		return nil, fmt.Errorf("platform %q: %w", p, err)
	}
	return &pl, nil
}
