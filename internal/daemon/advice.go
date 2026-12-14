package daemon

import (
	"context"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// Auto-move pacing: how often the daemon looks for memory-pressure advice,
// and how long a service it moved is left alone before it may be moved
// again, so a machine near the threshold doesn't shuffle services back and
// forth.
const (
	autoMoveEvery    = 30 * time.Second
	autoMoveCooldown = 10 * time.Minute
)

// autoMoveLoop carries out memory-pressure advice (DISPLACER_AUTO_MOVE),
// one service per round, until ctx ends. Other advice is only ever advised.
// moved maps "instance/service" to when the loop last moved it.
func (d *Daemon) autoMoveLoop(ctx context.Context) {
	if !d.cfg.Daemon.AutoMove {
		return
	}
	t := time.NewTicker(autoMoveEvery)
	defer t.Stop()
	moved := map[string]time.Time{}
	for {
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
		d.autoMoveOnce(ctx, moved)
	}
}

// autoMoveOnce applies the first memory-pressure advice that isn't cooling
// down, and only that one.
func (d *Daemon) autoMoveOnce(ctx context.Context, moved map[string]time.Time) {
	for _, c := range d.controllers() {
		for _, a := range c.Advise(ctx) {
			key := c.ID() + "/" + a.Service
			if a.Kind != controller.AdvicePressure || time.Since(moved[key]) < autoMoveCooldown {
				continue
			}
			moved[key] = time.Now()
			res, err := c.Apply(ctx, []string{a.ID})
			if err == nil && len(res.Failed) > 0 {
				err = errorString(res.Failed[0])
			}
			if err != nil {
				d.log.Warn("auto move", "instance", c.ID(), "service", a.Service, "err", err)
			} else {
				d.log.Info("auto move", "instance", c.ID(), "service", a.Service, "reason", a.Reason)
			}
			return
		}
	}
}

// errorString makes a failure message from an Apply result an error.
type errorString string

func (e errorString) Error() string { return string(e) }
