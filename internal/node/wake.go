package node

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"sync"
	"syscall"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// stopTimeout is how long a service has to exit when it's put to sleep or
// stopped before removal, unless its stop_grace_period says otherwise. It's
// compose's default.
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
// the ones the rules pick (decide) to sleep. A service's replicas count
// as one, by its first container's name: awake if any of them runs, used
// if any of them moved bytes.
func (r *Runtime) sleepIdle(ctx context.Context, now time.Time) error {
	cs, err := r.Engine.List(ctx, LabelNode+"="+r.Name, LabelRole+"=service")
	if err != nil {
		return err
	}
	others := r.otherReplicas(ctx, cs)
	keep := map[string]bool{}
	var ss []sleeper
	for _, c := range cs {
		if c.Name == "" || replicaIn(c.Labels) > 1 {
			continue
		}
		name := c.Name
		keep[name] = true
		o := others[name]
		awake := c.State == engine.StateRunning || o.awake
		if awake {
			bytes, read := o.bytes, o.read
			if c.State == engine.StateRunning {
				if u, err := r.Engine.Usage(ctx, c.ID); err == nil {
					bytes, read = bytes+u.RxB+u.TxB, true
				}
			}
			if read {
				r.sleep.observe(name, bytes, now)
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

// replicasSeen is what a set's replicas past the first did, for sleep.
type replicasSeen struct {
	awake bool   // one runs
	read  bool   // a running one's counters were read
	bytes uint64 // their network counters, added up
}

// otherReplicas is what the replicas past the first of each set in cs
// did, by the set's first container's name.
func (r *Runtime) otherReplicas(ctx context.Context, cs []engine.Workload) map[string]replicasSeen {
	out := map[string]replicasSeen{}
	for _, c := range cs {
		if replicaIn(c.Labels) == 1 || c.State != engine.StateRunning {
			continue
		}
		first := r.containerName(c.Labels[LabelProject], c.Labels[LabelService], "service")
		o := out[first]
		o.awake = true
		if u, err := r.Engine.Usage(ctx, c.ID); err == nil {
			o.read, o.bytes = true, o.bytes+u.RxB+u.TxB
		}
		out[first] = o
	}
	return out
}

// putToSleep stops a container, and the rest of its set if it has
// replicas, unless something used it since it was picked.
func (r *Runtime) putToSleep(ctx context.Context, name string, now time.Time) error {
	if err := r.sleep.lock(ctx, name); err != nil {
		return err
	}
	defer r.sleep.unlock(name)
	if !r.sleep.idle(name, now, r.opts.IdleSleep) {
		return nil
	}
	r.opts.Log.Info("idle: putting to sleep", "container", name, "idle_for", r.opts.IdleSleep)
	names := r.setOf(ctx, name)
	errs := make([]error, len(names))
	var wg sync.WaitGroup
	for i, n := range names {
		wg.Go(func() { errs[i] = r.Engine.Stop(ctx, n, stopTimeout) })
	}
	wg.Wait()
	return errors.Join(errs...)
}

// ensureAwake makes sure project's service is running here and ready,
// waking it (and the services it depends on here, as far as its
// depends_on asks) if it sleeps, and marks it used. A missing container
// is engine.ErrNotFound. A job isn't run again: it ran when its instance
// started.
func (r *Runtime) ensureAwake(ctx context.Context, project, service string, held map[string]bool) error {
	return r.ensureUp(ctx, project, service, needReady, held)
}

// need is how far along a service has to be before what asked for it goes
// on: started, or ready (healthy, or running with a port accepting).
type need int

const (
	needReady need = iota
	needStarted
)

// needOf is how far along dependency d has to be, by conds (a container's
// or spec's depends_on conditions): ready when conds don't say, as from an
// older laptop. A job's dependents need nothing more of it: it ran when its
// instance started, and isn't run again.
func needOf(conds map[string]string, d string) need {
	switch conds[d] {
	case wire.DependsStarted, wire.DependsCompleted:
		return needStarted
	}
	return needReady
}

// ensureUp is ensureAwake, going only as far as n. Only a stopped
// container is asleep and woken: one restarting after a crash, or not
// started yet, is left to its engine, and waited for only if n is
// needReady. One that runs once (a job, restart no or on-failure) never
// sleeps, so it's left as it is. held names the locks this goroutine
// already holds.
func (r *Runtime) ensureUp(ctx context.Context, project, service string, n need, held map[string]bool) error {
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
	if err != nil || ci.Running() || runsOnce(ci.Labels) {
		return err
	}
	ports := splitList(ci.Labels[LabelPorts])
	set := replicaNames(name, ci.Labels)
	set[0] = ci.ID
	awake := func(woke bool) func(context.Context, string) error {
		return func(ctx context.Context, id string) error { return r.waitAwake(ctx, id, ports, woke) }
	}
	if !ci.Stopped() {
		if n == needStarted {
			return nil
		}
		wctx, cancel := context.WithTimeout(ctx, r.opts.ReadyTimeout)
		defer cancel()
		return r.waitAny(wctx, set, awake(false))
	}
	// The wake goes on if the caller gives up: the next one finds it awake.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.opts.ReadyTimeout)
	defer cancel()
	conds := labelConditions(ci.Labels)
	for _, d := range splitList(ci.Labels[LabelDepends]) {
		if err := r.ensureUp(wctx, project, d, needOf(conds, d), held); err != nil && !errors.Is(err, engine.ErrNotFound) {
			return fmt.Errorf("waking %s for %s: %w", d, service, err)
		}
	}
	if err := r.start(wctx, project, service, ci); err != nil {
		return err
	}
	r.opts.Log.Info("woke", "container", name)
	if n == needReady {
		if err := r.waitAny(wctx, set, awake(true)); err != nil {
			return err
		}
	}
	r.sleep.touch(name, time.Now())
	r.wakeFollowers(wctx, project, service)
	return nil
}

// start starts a sleeping container, ci, and the rest of its set if it
// has replicas, if its owner's limits leave room for them all.
func (r *Runtime) start(ctx context.Context, project, service string, ci engine.Workload) error {
	r.limitMu.Lock()
	defer r.limitMu.Unlock()
	n := int64(replicasIn(ci.Labels))
	if err := r.fits(ctx, project, service, n*labelInt(ci.Labels, LabelMemory), n*labelInt(ci.Labels, LabelCPUs), 0); err != nil {
		return err
	}
	if err := r.Engine.Start(ctx, ci.ID); err != nil {
		return err
	}
	for _, name := range replicaNames(r.containerName(project, service, "service"), ci.Labels)[1:] {
		w, err := r.Engine.Inspect(ctx, name)
		if err == nil && !w.Running() {
			err = r.Engine.Start(ctx, w.ID)
		}
		if err != nil && !errors.Is(err, engine.ErrNotFound) {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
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
		if s.awake || s.ports || s.job || !contains(s.deps, service) || replicaIn(c.Labels) > 1 {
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

// waitAwake waits for a container to be ready: healthy when it has a
// healthcheck, else running with one of its ports accepting connections.
// It gives up at once on one that exited or keeps restarting, and waits
// through one Docker is restarting after a crash. woke says whether it
// waits for a container it woke, which fails as soon as it runs unhealthy.
func (r *Runtime) waitAwake(ctx context.Context, id string, ports []string, woke bool) error {
	exited, late := "exited", "not ready"
	if woke {
		exited, late = "exited as it woke", "not ready after waking"
	}
	for {
		ci, err := r.Engine.Inspect(ctx, id)
		if err != nil {
			return err
		}
		switch {
		case keepsRestarting(ci):
			return r.restartError(ctx, ci)
		case ci.Stopped():
			return notRunning(ci, exited)
		case ci.Health != "":
			switch {
			case ci.Health == engine.HealthHealthy:
				return nil
			case ci.Health == engine.HealthUnhealthy && woke && ci.Running():
				return fmt.Errorf("%s woke unhealthy", ci.Name)
			}
		case ci.Running() && (len(ports) == 0 || accepting(ctx, ci, ports)):
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s %s: %w", ci.Name, late, ctx.Err())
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
