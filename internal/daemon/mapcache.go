package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/maplayout"
)

// The Map's layout, kept per project: each layout is fed the last one's
// Placement (Input.Previous), so machines and containers keep their places
// as things change and a move changes only what moved. A map whose input
// hasn't changed is served from the last layout.

// MapView is GET /app/v1/map/{id}: the page's side, the geometry, and the
// trail a container takes from each machine to each other. Shown is the
// worktree to show first when the ID asked for was a worktree's.
type MapView struct {
	MapDecor `tstype:",extends"`
	Version  string                     `json:"version"`
	Shown    string                     `json:"shown,omitempty"`
	Layout   maplayout.Result           `json:"layout"`
	Trails   map[string]maplayout.Trail `json:"trails"`
}

// mapCache is the layouts: the last Placement and answer per project.
type mapCache struct {
	mu   sync.Mutex
	prev map[string]*maplayout.Placement
	last map[string]mapEntry
}

// mapEntry is a project's last map and the hash of the input it was made
// from.
type mapEntry struct {
	key  string
	view MapView
}

// newMapCache is an empty mapCache.
func newMapCache() *mapCache {
	return &mapCache{prev: map[string]*maplayout.Placement{}, last: map[string]mapEntry{}}
}

// mapOpts are the layout's options: displacer's proportions, with each host's
// roads, so the page re-lays a moved container's routes as Layout would.
var mapOpts = maplayout.Options{Roads: true}

// mapRoutes registers the Map's route over b.
func mapRoutes(mux *http.ServeMux, b Backend) {
	maps := newMapCache()
	get(mux, "/app/v1/map/{id}", func(r *http.Request) (any, error) {
		return maps.view(r.Context(), b, r.PathValue("id"))
	})
}

// view is the map that shows id: its base's, with id's worktree shown.
func (c *mapCache) view(ctx context.Context, b Backend, id string) (MapView, error) {
	base, wt, err := mapTarget(b.Info(), id, b.Snapshot())
	if err != nil {
		return MapView{}, err
	}
	src, err := mapInputsOf(ctx, b, base)
	if err != nil {
		return MapView{}, err
	}
	in, decor := buildMap(src)
	key, err := hashOf(in, decor)
	if err != nil {
		return MapView{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.last[base]; ok && e.key == key {
		v := e.view
		v.Shown = wt
		return v, nil
	}
	in.Previous = c.prev[base]
	r := maplayout.Layout(in, mapOpts)
	if len(r.Problems) > 0 {
		slog.Debug("map layout", "project", base, "problems", r.Problems)
	}
	c.prev[base] = &r.Placement
	v := MapView{MapDecor: decor, Version: key[:16], Layout: r, Trails: trailsOf(r)}
	c.last[base] = mapEntry{key: key, view: v}
	v.Shown = wt
	return v, nil
}

// mapTarget is the base whose map shows id, and the worktree in it ("" for
// the base itself).
func mapTarget(in Info, id string, snap *Snapshot) (base, wt string, err error) {
	for _, q := range in.Projects {
		if q.Name != id {
			continue
		}
		if q.Instance == instance.BaseName {
			return id, "", nil
		}
		base = q.Project
		if st, _, err := snap.Status(context.Background(), id); err == nil && st.Base != "" {
			base = st.Base
		}
		for _, p := range in.Projects {
			if p.Name == base {
				return base, q.Instance, nil
			}
		}
		return "", "", fmt.Errorf("%s: its base %s is not here: %w", id, base, ErrNotFound)
	}
	return "", "", fmt.Errorf("no project %s: %w", id, ErrNotFound)
}

// mapInputsOf reads what a base's map is made of, from the snapshot.
func mapInputsOf(ctx context.Context, b Backend, id string) (mapInputs, error) {
	snap := b.Snapshot()
	st, _, err := snap.Status(ctx, id)
	if err != nil {
		return mapInputs{}, err
	}
	in := b.Info()
	src := mapInputs{in: in, base: st, rates: b.EdgeRates(id), extra: b.MapExtra(st.Project), now: time.Now(),
		hostOf: func(machine string, local bool) string {
			if local {
				return localHost()
			}
			return b.HostOf(machine)
		}}
	for _, p := range in.Projects {
		if p.Project != st.Project || p.Instance == instance.BaseName || p.Name == id {
			continue
		}
		ov, _, err := snap.Status(ctx, p.Name)
		if err != nil {
			ov = controller.Status{Project: p.Project, Instance: p.Instance, ID: p.Name, Branch: p.Branch, State: p.State}
		}
		ov.Dir = p.Dir
		src.overlays = append(src.overlays, ov)
	}
	return src, nil
}

// hashOf is the SHA-256 of vs as JSON, in hex.
func hashOf(vs ...any) (string, error) {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, v := range vs {
		if err := enc.Encode(v); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// trailsOf is the trail from each machine with a container to each other
// machine, keyed "from>to": it depends only on the two machines.
func trailsOf(r maplayout.Result) map[string]maplayout.Trail {
	first := map[string]string{}
	for _, c := range r.Containers {
		if _, ok := first[c.Host]; !ok {
			first[c.Host] = c.ID
		}
	}
	out := map[string]maplayout.Trail{}
	for _, a := range r.Hosts {
		if first[a.ID] == "" {
			continue
		}
		for _, b := range r.Hosts {
			if a.ID == b.ID {
				continue
			}
			if t, err := maplayout.MoveTrail(r, first[a.ID], b.ID, maplayout.Options{}); err == nil {
				t.Container, t.Path = "", nil
				out[a.ID+">"+b.ID] = t
			}
		}
	}
	return out
}
