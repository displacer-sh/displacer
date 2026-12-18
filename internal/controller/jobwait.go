package controller

import (
	"context"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// jobProgressEvery is how often a wait for a job says it still runs, so
// up doesn't look stuck while a long migration works.
const jobProgressEvery = time.Minute

// waitService waits for svc, started on n with NoWait, to be ready, or
// for a job to finish. A job is waited for as long as it runs, as compose
// waits for service_completed_successfully, and every
// jobProgressEvery the wait says it's still running. ctx still ends it.
func (c *Controller) waitService(ctx context.Context, svc, n string) error {
	return c.waitSaying(ctx, svc, n, jobProgressEvery, func(ctx context.Context) error {
		return c.nodeFor(n).WaitService(ctx, wire.Ref{Project: c.id, Service: svc})
	})
}

// waitSaying is waitService with its wait and how often a job's says it
// still runs.
func (c *Controller) waitSaying(ctx context.Context, svc, n string, every time.Duration, wait func(context.Context) error) error {
	if s := c.proj.Services[svc]; s == nil || !s.IsJob() {
		return wait(ctx)
	}
	done := make(chan error, 1)
	go func() { done <- wait(ctx) }() // waited for below: wait returns once ctx ends
	began := time.Now()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-tick.C:
			c.say(Event{Service: svc, To: n}, "%s is still running on %s (%s so far)", svc, n, time.Since(began).Round(time.Second))
		}
	}
}
