package node

import (
	"context"
	"fmt"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// readyPoll is how often waitReady looks at the container.
const readyPoll = 250 * time.Millisecond

// WaitService waits for a service RunService started with NoWait: until
// it's ready (one of its replicas, if it has them), or for a job until it
// has exited 0, however long it runs. Its errors are RunService's: the
// container exited, was still unhealthy or wasn't ready in time. A service the team's server or base runs here isn't the
// owner's container, and there is nothing to wait for.
func (r *Runtime) WaitService(ctx context.Context, ref wire.Ref) error {
	if _, ok := r.boundBase(ref.Project, ref.Service); ok {
		return nil
	}
	if _, ok := r.bound(ref.Project, ref.Service); ok {
		return nil
	}
	name := r.containerName(ref.Project, ref.Service, "service")
	ci, err := r.Engine.Inspect(ctx, name)
	if err != nil {
		return err
	}
	if isJob(ci.Labels) {
		return r.waitDone(ctx, name)
	}
	return r.waitAny(ctx, replicaNames(name, ci.Labels), r.waitReady)
}

// waitReady waits up to the ready timeout for "healthy" when a
// healthcheck exists, else for the container to stay running for a
// moment. Unhealthy while it runs is still starting: Docker turns it
// healthy again once a check passes, as a slow first start often needs.
// Restarting after a crash is still starting too, as compose waits
// through a service that crashes once before what it needs is there. So
// the wait fails early only when the container stops with no restart
// coming or keeps restarting, and fails with wire.ErrUnhealthy when it
// ran out with the container running and unhealthy.
func (r *Runtime) waitReady(ctx context.Context, id string) error {
	wctx, cancel := context.WithTimeout(ctx, r.opts.ReadyTimeout)
	defer cancel()
	var runningSince time.Time
	var last engine.Workload
	for {
		ci, err := r.Engine.Inspect(wctx, id)
		if err != nil {
			if wctx.Err() == nil {
				return err
			}
			return r.notReady(ctx, wctx, last)
		}
		last = ci
		if keepsRestarting(ci) {
			return r.restartError(ctx, ci)
		}
		if done, err := readyNow(ci, &runningSince); done {
			return err
		}
		select {
		case <-wctx.Done():
			return r.notReady(ctx, wctx, last)
		case <-time.After(readyPoll):
		}
	}
}

// readyNow is one look at a container waitReady waits for: done with nil
// when it's ready, or runs once and exited 0, done with an error when it
// can't be, else not done.
// runningSince is when it was first seen running without a healthcheck.
func readyNow(ci engine.Workload, runningSince *time.Time) (bool, error) {
	switch {
	case finishedNow(ci):
		return true, nil // it runs once (restart no or on-failure), and it's done
	case ci.Stopped():
		return true, notRunning(ci, "exited")
	case ci.Health == engine.HealthHealthy:
		return true, nil
	case ci.State == engine.StateRestarting:
		*runningSince = time.Time{}
		return false, nil // Docker starts it again; keepsRestarting gives up
	case ci.Health == engine.HealthUnhealthy && !ci.Running():
		return true, notRunning(ci, "is "+string(ci.State)) // not "unhealthy": IsUnhealthy would read it as running
	case ci.Health != "":
		return false, nil // starting, or unhealthy for now
	case ci.Running():
		if runningSince.IsZero() {
			*runningSince = time.Now()
		} else if time.Since(*runningSince) > time.Second {
			return true, nil
		}
	default:
		*runningSince = time.Time{}
	}
	return false, nil
}

// notReady is waitReady's error when wctx ended before the container was
// ready: wire.ErrUnhealthy if the ready timeout ran out with it running
// and unhealthy, that it's restarting if it ran out with it restarting,
// else not ready with why the wait ended.
func (r *Runtime) notReady(ctx, wctx context.Context, last engine.Workload) error {
	name := last.Name
	if name == "" {
		name = "the container"
	}
	if ctx.Err() == nil && last.State == engine.StateRestarting {
		return fmt.Errorf("%s not ready after %s: it's restarting (%d restarts)", name, r.opts.ReadyTimeout, last.Restarts)
	}
	if ctx.Err() == nil && last.Health == engine.HealthUnhealthy {
		return fmt.Errorf("%s %w after %s", name, wire.ErrUnhealthy, r.opts.ReadyTimeout)
	}
	return fmt.Errorf("%s not ready: %w", name, wctx.Err())
}
