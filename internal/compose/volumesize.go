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

// binaryUnit is the "i" of Gi or GiB, which go-units doesn't take: its
// units are binary already.
var binaryUnit = regexp.MustCompile(`([kKmMgGtTpP])[iI]([bB]?)$`)

// volumeExt is a named volume's x-displacer extension. Size is a string
// such as "20Gi", or a number of bytes.
type volumeExt struct {
	Size any `mapstructure:"size"`
}

// volumeSizes maps each top-level named volume that names a size to it,
// in bytes.
func volumeSizes(vols types.Volumes) (map[string]int64, error) {
	out := map[string]int64{}
	for name, vc := range vols {
		var ext volumeExt
		if err := getExt(vc.Extensions, &ext); err != nil {
			return nil, fmt.Errorf("volume %s: %w", name, err)
		}
		if ext.Size == nil {
			continue
		}
		n, err := parseVolumeSize(ext.Size)
		if err != nil {
			return nil, fmt.Errorf("volume %s: %w", name, err)
		}
		out[name] = n
	}
	return out, nil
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

// applyVolumeSizes sets Size on every service mount of a named volume
// that names one.
func applyVolumeSizes(p *Project, sizes map[string]int64) {
	for _, s := range p.Services {
		for i, v := range s.Volumes {
			if !v.Bind && v.Source != "" {
				s.Volumes[i].Size = sizes[v.Source]
			}
		}
	}
}
