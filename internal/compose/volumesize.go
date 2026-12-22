package compose

import (
	"fmt"
	"regexp"

	"github.com/compose-spec/compose-go/v2/types"
	"github.com/docker/go-units"
)

// A named volume may say how big it should be, for an engine that sizes
// volumes up front (Kubernetes claims):
//
//	volumes:
//	  pgdata:
//	    x-displacer: {size: 20Gi}
//
// Sizes are binary, as compose's mem_limit is: 20g, 20Gi and 20GiB are
// all 20 × 2³⁰ bytes. Docker volumes have no size and ignore it.
//
// A volume may also say it's a cache, which a service can fill again:
//
//	volumes:
//	  gocache:
//	    x-displacer: {cache: true}
//
// A move between machines of different CPU architectures doesn't copy a
// cache, since what's built for one is no use on the other, and a move
// to a machine that has a cache of its own keeps that one.

// binaryUnit is the "i" of Gi or GiB, which go-units doesn't take: its
// units are binary already.
var binaryUnit = regexp.MustCompile(`([kKmMgGtTpP])[iI]([bB]?)$`)

// volumeExt is a named volume's x-displacer extension. Size is a string
// such as "20Gi", or a number of bytes.
type volumeExt struct {
	Size  any  `mapstructure:"size"`
	Cache bool `mapstructure:"cache"`
}

// volumeExts reads each top-level named volume's x-displacer: the size
// in bytes of those that name one, and which are caches.
func volumeExts(vols types.Volumes) (sizes map[string]int64, caches map[string]bool, err error) {
	sizes, caches = map[string]int64{}, map[string]bool{}
	for name, vc := range vols {
		var ext volumeExt
		if err := getExt(vc.Extensions, &ext); err != nil {
			return nil, nil, fmt.Errorf("volume %s: %w", name, err)
		}
		if ext.Cache {
			caches[name] = true
		}
		if ext.Size == nil {
			continue
		}
		n, err := parseVolumeSize(ext.Size)
		if err != nil {
			return nil, nil, fmt.Errorf("volume %s: %w", name, err)
		}
		sizes[name] = n
	}
	return sizes, caches, nil
}

// parseVolumeSize is x-displacer.size in bytes: a size such as 20Gi, or a
// whole number of bytes.
func parseVolumeSize(v any) (int64, error) {
	var n int64
	switch v := v.(type) {
	case string:
		b, err := units.RAMInBytes(binaryUnit.ReplaceAllString(v, "$1$2"))
		if err != nil {
			return 0, fmt.Errorf("x-displacer.size: want a size such as 20Gi, got %q", v)
		}
		n = b
	case int:
		n = int64(v)
	case int64:
		n = v
	case uint64:
		n = int64(v)
	default:
		return 0, fmt.Errorf("x-displacer.size: want a size such as 20Gi, got %v", v)
	}
	if n <= 0 {
		return 0, fmt.Errorf("x-displacer.size: want a size above zero, got %v", v)
	}
	return n, nil
}

// applyVolumeExts sets Size and Cache on every service mount of a named
// volume.
func applyVolumeExts(p *Project, sizes map[string]int64, caches map[string]bool) {
	for _, s := range p.Services {
		for i, v := range s.Volumes {
			if !v.Bind && v.Source != "" {
				s.Volumes[i].Size = sizes[v.Source]
				s.Volumes[i].Cache = caches[v.Source]
			}
		}
	}
}
