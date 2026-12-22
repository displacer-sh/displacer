package controller

import (
	"fmt"

	"displacer.sh/displacer/internal/wire"
)

// A volume the compose file marks x-displacer.cache holds what a service
// can make again, such as a build cache. A move leaves it behind when
// copying it is no use or would undo something:
//
//   - the two nodes run different CPU architectures, so what was built on
//     one is no use on the other, and copying gigabytes of it can take
//     longer than building again;
//   - the target has a copy of its own with data in it, from the last time
//     the service ran there, which is the one worth keeping.
//
// Each node keeps its own copy, so a service that comes back finds its
// cache. A service with a platform runs the same architecture everywhere,
// and an older node that doesn't say its architecture gets the copy as
// before.

// skipCaches takes svc's cache volumes that shouldn't move out of src,
// and says which it left behind.
func (c *Controller) skipCaches(svc, from, to string, src, dst wire.VolumesInfo, notes []string) (wire.VolumesInfo, []string) {
	s := c.proj.Services[svc]
	caches := map[string]string{} // volume name → its name in the compose file
	for i, v := range s.Volumes {
		if v.Cache {
			caches[c.volumeName(svc, i, v)] = v.Source
		}
	}
	if len(caches) == 0 {
		return src, notes
	}
	crossArch := src.Arch != "" && dst.Arch != "" && src.Arch != dst.Arch && (s.Run == nil || s.Run.Platform == "")
	hasOwn := map[string]bool{}
	for _, v := range dst.Volumes {
		hasOwn[v.Name] = v.Exists && !v.Empty
	}
	kept := src
	kept.Volumes = nil
	for _, v := range src.Volumes {
		name, cache := caches[v.Name]
		switch {
		case !cache || !v.Exists || v.Empty:
			kept.Volumes = append(kept.Volumes, v)
		case crossArch:
			notes = append(notes, fmt.Sprintf("cache %s isn't copied: %s runs %s and %s runs %s, so %s starts with %s's own",
				name, from, src.Arch, to, dst.Arch, svc, to))
		case hasOwn[v.Name]:
			notes = append(notes, fmt.Sprintf("cache %s isn't copied: %s has its own from before, which %s uses", name, to, svc))
		default:
			kept.Volumes = append(kept.Volumes, v)
		}
	}
	return kept, notes
}
