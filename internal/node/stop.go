package node

import (
	"context"
	"errors"
	"sync"

	"displacer.sh/displacer/internal/engine"
)

// removeGracefully removes a workload, first letting it shut down if it
// writes to a volume (stopGracefully).
func (r *Runtime) removeGracefully(ctx context.Context, id string) error {
	r.stopGracefully(ctx, id)
	return r.Engine.Remove(ctx, id)
}

// stopGracefully stops each running workload in ids that writes to a
// volume, all at once, and waits for them. Each gets its stop_signal and
// stop_grace_period, which the engine has from its Spec, or SIGTERM and
// stopTimeout (compose's defaults), before it's killed. A database
// removed after this has shut down cleanly, so the files it leaves in
// its volume are consistent and a move copies them whole. Removing a
// running one kills it at once, as a crash would.
//
// A workload without a volume is left for Remove: it holds nothing a
// kill could lose, and a process that ignores SIGTERM would hold up every
// re-create of it. A failure is logged, and the Remove that follows kills
// what's left.
func (r *Runtime) stopGracefully(ctx context.Context, ids ...string) {
	var wg sync.WaitGroup
	for _, id := range ids {
		w, err := r.Engine.Inspect(ctx, id)
		if err != nil {
			if !errors.Is(err, engine.ErrNotFound) {
				r.opts.Log.Warn("inspect before stopping", "container", id, "err", err)
			}
			continue
		}
		if !w.Running() || len(w.Volumes) == 0 {
			continue
		}
		wg.Go(func() {
			r.opts.Log.Info("stopping before removal", "container", w.Name, "volumes", w.Volumes)
			if err := r.Engine.Stop(ctx, id, stopTimeout); err != nil && !errors.Is(err, engine.ErrNotFound) {
				r.opts.Log.Warn("stop before removal", "container", w.Name, "err", err)
			}
		})
	}
	wg.Wait()
}
