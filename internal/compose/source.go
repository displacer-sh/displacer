package compose

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"displacer.sh/displacer/internal/srcsync"
)

// A bind mount of a directory of the project that holds files git tracks
// is source: on a node other than the laptop the service mounts a synced
// copy of it instead (srcsync), so the bind mount doesn't keep it on the
// laptop. Single files, paths outside the project and directories of data
// git doesn't track stay bind mounts and keep the service here, as does
// x-displacer.sync: false.

// markSources sets Sync on each of p's bind mounts that is source.
func markSources(p *Project) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tracked := map[string]bool{}
	for _, s := range p.Services {
		if s.NoSync {
			continue
		}
		for i, v := range s.Volumes {
			if !v.Bind || v.Secret != "" || !inside(p.Dir, v.Source) {
				continue
			}
			if fi, err := os.Stat(v.Source); err != nil || !fi.IsDir() {
				continue
			}
			t, seen := tracked[v.Source]
			if !seen {
				t = srcsync.Tracked(ctx, v.Source)
				tracked[v.Source] = t
			}
			s.Volumes[i].Sync = t
		}
	}
}

// inside reports whether path is dir or under it.
func inside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && !filepath.IsAbs(rel)
}

// Sources is the indexes in Volumes of s's synced source.
func (s *Service) Sources() []int {
	var out []int
	for i, v := range s.Volumes {
		if v.Sync {
			out = append(out, i)
		}
	}
	return out
}
