package node

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"syscall"
	"time"

	"displacer.sh/displacer/internal/engine"
)

// stopTimeout is how long a service has to exit when it is put to sleep.
const stopTimeout = 10 * time.Second

// SleepIdleEvery puts idle service containers to sleep until ctx ends; it
// does nothing when Options.IdleSleep is 0.
func (r *Runtime) SleepIdleEvery(ctx context.Context) {
	d := r.opts.IdleSleep
	if d <= 0 {
		return
	}
	t := time.NewTicker(min(max(d/4, time.Second), time.Minute))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := r.sleepIdle(ctx, time.Now()); err != nil && ctx.Err() == nil {
				r.opts.Log.Warn("idle sleep", "err", err)
			}
		}
	}
}

// sleepIdle looks at every service container on this node once and puts
// the ones the rules pick (decide) to sleep.
func (r *Runtime) sleepIdle(ctx context.Context, now time.Time) error {
	cs, err := r.Engine.List(ctx, LabelNode+"="+r.Name, LabelRole+"=service")
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	var ss []sleeper
	for _, c := range cs {
		if c.Name == "" {
			continue
		}
		name := c.Name
		keep[name] = true
		awake := c.State == engine.StateRunning
		if awake {
			if u, err := r.Engine.Usage(ctx, c.ID); err == nil {
				r.sleep.observe(name, u.RxB+u.TxB, now)
			}
		}
		s := sleeperOf(name, c.Labels, awake)
		s.idle = r.sleep.idle(name, now, r.opts.IdleSleep)
		ss = append(ss, s)
	}
	r.sleep.forget(keep)
	for _, s := range decide(ss) {
		if err := r.putToSleep(ctx, s.name, now); err != nil {
			r.opts.Log.Warn("idle sleep", "container", s.name, "err", err)
		}
	}
	return nil
}

// putToSleep stops a container unless something used it since it was
// picked.
func (r *Runtime) putToSleep(ctx context.Context, name string, now time.Time) error {
	if err := r.sleep.lock(ctx, name); err != nil {
		return err
	}
	defer r.sleep.unlock(name)
	if !r.sleep.idle(name, now, r.opts.IdleSleep) {
		return nil
	}
	r.opts.Log.Info("idle: putting to sleep", "container", name, "idle_for", r.opts.IdleSleep)
	return r.Engine.Stop(ctx, name, stopTimeout)
}

// ensureAwake makes sure project's service is running here, waking it
// (and the services it depends on here) if it sleeps, and marks it used.
// held names the locks this goroutine already holds. A missing container
// is engine.ErrNotFound. A job isn't run again: it ran when its instance
// started.
func (r *Runtime) ensureAwake(ctx context.Context, project, service string, held map[string]bool) error {
	name := r.containerName(project, service, "service")
	if held[name] {
		return nil
	}
	if err := r.sleep.lock(ctx, name); err != nil {
		return err
	}
	held[name] = true
	defer func() {
		delete(held, name)
		r.sleep.unlock(name)
	}()
	r.sleep.touch(name, time.Now()) // a sleep that waits for the lock now leaves it be
	ci, err := r.Engine.Inspect(ctx, name)
	if err != nil || ci.Running() {
		return err
	}
	if isJob(ci.Labels) {
		return nil
	}
	// The wake goes on if the caller gives up: the next one finds it awake.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.opts.ReadyTimeout)
	defer cancel()
	for _, d := range splitList(ci.Labels[LabelDepends]) {
		if err := r.ensureAwake(wctx, project, d, held); err != nil && !errors.Is(err, engine.ErrNotFound) {
			return fmt.Errorf("waking %s for %s: %w", d, service, err)
		}
	}
	if err := r.start(wctx, project, service, ci); err != nil {
		return err
	}
	r.opts.Log.Info("woke", "container", name)
	if err := r.waitAwake(wctx, ci.ID, splitList(ci.Labels[LabelPorts])); err != nil {
		return err
	}
	r.sleep.touch(name, time.Now())
	r.wakeFollowers(wctx, project, service)
	return nil
}

// start starts a sleeping container if its owner's limits leave room.
func (r *Runtime) start(ctx context.Context, project, service string, ci engine.Workload) error {
	r.limitMu.Lock()
	defer r.limitMu.Unlock()
	if err := r.fits(ctx, project, service, labelInt(ci.Labels, LabelMemory), labelInt(ci.Labels, LabelCPUs), false); err != nil {
		return err
	}
	return r.Engine.Start(ctx, ci.ID)
}

// wakeFollowers starts the sleeping workers of project here that depend on
// service, without waiting for them. It doesn't wake their other
// dependencies: taking their locks while holding service's could deadlock
// with another wake, and the worker restarts until they answer. A worker
// whose lock is taken is left to whoever is waking or stopping it.
func (r *Runtime) wakeFollowers(ctx context.Context, project, service string) {
	cs, err := r.Engine.List(ctx, LabelProject+"="+project, LabelNode+"="+r.Name, LabelRole+"=service")
	if err != nil {
		return
	}
	for _, c := range cs {
		s := sleeperOf("", c.Labels, c.State == engine.StateRunning)
		if s.awake || s.ports || s.job || !contains(s.deps, service) {
			continue
		}
		name := r.containerName(project, s.service, "service")
		if !r.sleep.tryLock(name) {
			continue
		}
		ci, err := r.Engine.Inspect(ctx, name)
		if err == nil && !ci.Running() {
			err = r.start(ctx, project, s.service, ci)
		}
		if err != nil {
			r.opts.Log.Warn("waking worker", "container", name, "err", err)
		} else {
			r.opts.Log.Info("woke", "container", name, "with", service)
			r.sleep.touch(name, time.Now())
		}
		r.sleep.unlock(name)
	}
}

// waitAwake waits for a woken container: healthy when it has a
// healthcheck, else running with one of its ports accepting connections.
func (r *Runtime) waitAwake(ctx context.Context, id string, ports []string) error {
	for {
		ci, err := r.Engine.Inspect(ctx, id)
		if err != nil {
			return err
		}
		switch {
		case ci.Health != "":
			switch ci.Health {
			case "healthy":
				return nil
			case "unhealthy":
				return fmt.Errorf("%s woke unhealthy", ci.Name)
			}
		case ci.Stopped():
			return notRunning(ci, "exited as it woke")
		case ci.Running() && (len(ports) == 0 || accepting(ctx, ci, ports)):
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s not ready after waking: %w", ci.Name, ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// accepting reports whether one of a container's ports takes a
// connection. It asks the container's own address first: a published
// port may be answered by Docker's proxy before the service listens. A
// refusal there means the address is reachable but nothing listens yet.
// Where the container's address can't be reached (Docker Desktop), the
// published port has to do.
func accepting(ctx context.Context, ci engine.Workload, ports []string) bool {
	d := net.Dialer{Timeout: 300 * time.Millisecond}
	for _, p := range ports {
		port, _ := strconv.Atoi(p)
		for _, ip := range ci.IPs {
			c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), p))
			if err == nil {
				_ = c.Close()
				return true
			}
			if errors.Is(err, syscall.ECONNREFUSED) {
				return false
			}
		}
		if addr := ci.Ports[port]; addr != "" {
			if c, err := d.DialContext(ctx, "tcp", addr); err == nil {
				_ = c.Close()
				return true
			}
		}
	}
	return false
}
