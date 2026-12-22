package compose

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"

	"displacer.sh/displacer/internal/wire"
)

// A top-level named volume may say how it's made:
//
//	volumes:
//	  prefix:
//	    driver_opts: {type: tmpfs, device: tmpfs}
//
// Each node makes it that way. What that means for a move depends on where
// its data is:
//
//   - A tmpfs holds nothing that outlives its containers, so a move makes
//     it again on the target and copies nothing.
//   - Any other driver_opts (o: bind with a host path, an NFS or CIFS
//     share, a block device) or another driver (a plugin) keeps the data
//     outside Docker, somewhere this machine reaches. Copying it would
//     fork data that has one home, and a server may not reach that home at
//     all, so the service stays on this machine, as with a bind mount.
//
// Labels go on the volume and change nothing else.

// applyVolumeDefs sets Made on every service mount of a top-level named
// volume, and warns about what of the volume isn't applied.
func applyVolumeDefs(p *Project, cp *types.Project) {
	warned := map[string]bool{} // each volume's warnings go on the first service that mounts it
	for _, name := range p.SortedNames() {
		s := p.Services[name]
		for i, v := range s.Volumes {
			vc, ok := cp.Volumes[v.Source]
			if v.Bind || v.Source == "" || !ok {
				continue
			}
			s.Volumes[i].Made = wire.VolumeOptions{
				Driver: vc.Driver, DriverOpts: maps.Clone(map[string]string(vc.DriverOpts)), Labels: maps.Clone(map[string]string(vc.Labels)),
			}
			if warned[v.Source] {
				continue
			}
			warned[v.Source] = true
			s.Warnings = append(s.Warnings, unappliedVolumeDef(cp.Name, v.Source, vc)...)
		}
	}
}

// unappliedVolumeDef is the warnings for what of top-level volume name
// isn't applied: displacer names every volume itself, per instance, so
// it neither uses an external volume nor takes another name.
func unappliedVolumeDef(project, name string, vc types.VolumeConfig) []string {
	var out []string
	if vc.External {
		out = append(out, fmt.Sprintf("volume %s: external is not applied (displacer makes and names its own volume, empty at first)", name))
	} else if vc.Name != "" && vc.Name != project+"_"+name {
		out = append(out, fmt.Sprintf("volume %s: name is not applied (displacer names its volumes itself)", name))
	}
	return out
}

// Tied says why the service can only run on this machine: it bind-mounts
// host paths, mounts a secret or config file from this machine
// (read_only: true), or mounts a named volume whose data lives outside
// Docker (wire.VolumeOptions.Outside). It's "" for a service that can
// move. Secrets and configs alone don't tie a service: their contents go
// with it, nor does its source (Volume.Sync), which is synced to it.
func (s *Service) Tied() string {
	for _, v := range s.Volumes {
		if v.Bind && v.Secret == "" && !v.Sync {
			return "bind-mounts host paths"
		}
	}
	for _, v := range s.Volumes {
		if v.Bind && v.Secret != "" {
			return fmt.Sprintf("mounts %s from this machine (with read_only: true it can't be copied in)", v.Secret)
		}
	}
	for _, v := range s.Volumes {
		if v.Bind || !v.Made.Outside() {
			continue
		}
		if d := v.Made.Driver; d != "" && d != "local" {
			return fmt.Sprintf("mounts volume %s from volume driver %s", v.Source, d)
		}
		if slices.Contains(strings.Split(v.Made.DriverOpts["o"], ","), "bind") {
			return fmt.Sprintf("mounts volume %s, a host path on this machine (driver_opts o: bind)", v.Source)
		}
		return fmt.Sprintf("mounts volume %s, whose data is outside Docker (driver_opts type: %s)", v.Source, v.Made.DriverOpts["type"])
	}
	return ""
}
