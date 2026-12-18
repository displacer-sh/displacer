package node

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// A service with deploy.replicas runs that many containers here, a set
// that starts, sleeps, wakes and goes together. Each holds the service's
// name in the project's network, as under compose, so a caller on this
// node gets Docker's DNS round robin; a stream from anywhere else comes
// through DialService, which takes the ready ones in turn.

// LabelReplica is which of its service's containers a container is, from
// 1, and LabelReplicas how many the service runs here. A service that runs
// one has neither, as before replicas.
const (
	LabelReplica  = "io.displacer.replica"
	LabelReplicas = "io.displacer.replicas"
)

// unsupportedReplicas is what an engine lists in Caps.Unsupported when it
// runs one container per service whatever the spec asks.
const unsupportedReplicas = "replicas"

// replicasIn is how many containers a service runs, by the labels of any
// of them: 1 without the label.
func replicasIn(labels map[string]string) int {
	return max(int(labelInt(labels, LabelReplicas)), 1)
}

// replicaIn is which of its set a container is, by its labels: 1 without
// the label.
func replicaIn(labels map[string]string) int {
	return max(int(labelInt(labels, LabelReplica)), 1)
}

// replicaName is the name of replica i of the set whose first container
// is named first. The first keeps the name a service has always had, so
// one that runs a single container is named as before, and the sleep
// book, limits and logs know the set by it. The others add ".i": a dot,
// since compose service names far more often carry "_" or "-" and one
// could end in "_2".
func replicaName(first string, i int) string {
	if i <= 1 {
		return first
	}
	return first + "." + strconv.Itoa(i)
}

// replicaNames is the names of the set whose first container is named
// first and has labels.
func replicaNames(first string, labels map[string]string) []string {
	n := replicasIn(labels)
	out := make([]string, n)
	for i := range n {
		out[i] = replicaName(first, i+1)
	}
	return out
}

// replicaCount is how many containers spec s runs here: its Replicas, but
// one for a job, for a service in another's network (each would hold the
// same ports there), or on an engine that can't run more.
func (r *Runtime) replicaCount(s wire.ServiceSpec) int {
	if s.Replicas <= 1 || s.Job || s.NetworkOf != "" || slices.Contains(r.Engine.Caps().Unsupported, unsupportedReplicas) {
		return 1
	}
	return s.Replicas
}

// replicaAlias is replica i's own name in s's network, if the spec gives
// one (ServiceSpec.ReplicaAliases).
func replicaAlias(s wire.ServiceSpec, i int) []string {
	if i < 1 || i > len(s.ReplicaAliases) || s.ReplicaAliases[i-1] == "" {
		return nil
	}
	return []string{s.ReplicaAliases[i-1]}
}

// serviceWorkloads is every container of project's service here, all its
// replicas, found by their labels.
func (r *Runtime) serviceWorkloads(ctx context.Context, project, service string) ([]engine.Workload, error) {
	return r.Engine.List(ctx, LabelProject+"="+project, LabelNode+"="+r.Name, LabelService+"="+service, LabelRole+"=service")
}

// setOf is the names of the set a service's first container (named first)
// heads, by inspecting it: just first if it isn't there.
func (r *Runtime) setOf(ctx context.Context, first string) []string {
	ci, err := r.Engine.Inspect(ctx, first)
	if err != nil {
		return []string{first}
	}
	return replicaNames(first, ci.Labels)
}

// waitAny waits for each of ids with wait, all at once, and returns nil as
// soon as one is ready: a service with replicas is ready for what depends
// on it once one of them is. One that fails before then (keeps restarting,
// exits) is logged and the rest are waited for, since the service runs
// without it; status shows how many are ready. Only when every one fails
// is that an error, the first one's.
func (r *Runtime) waitAny(ctx context.Context, ids []string, wait func(context.Context, string) error) error {
	if len(ids) == 1 {
		return wait(ctx, ids[0])
	}
	ctx, cancel := context.WithCancel(ctx)
	errs := make(chan error, len(ids))
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() { errs <- wait(ctx, id) })
	}
	defer func() {
		cancel() // the rest stop waiting
		wg.Wait()
	}()
	var failed []error
	for range ids {
		err := <-errs
		if err == nil {
			return nil
		}
		failed = append(failed, err)
		if len(failed) < len(ids) {
			r.opts.Log.Warn("replica not ready", "err", err)
		}
	}
	return fmt.Errorf("%w (and none of its other %d replicas is ready)", failed[0], len(ids)-1)
}

// listedReady reports whether a container as a list shows it is ready:
// running, and healthy if it has a healthcheck. A list has only the
// engine's words for its health ("Up 3 minutes (healthy)").
func listedReady(c engine.Workload) bool {
	return c.Running() && !strings.Contains(c.Status, "(unhealthy)") && !strings.Contains(c.Status, "(health: starting)")
}

// inspectedReady reports whether an inspected container takes streams:
// running, and healthy if it has a healthcheck.
func inspectedReady(ci engine.Workload) bool {
	return ci.Running() && (ci.Health == "" || ci.Health == engine.HealthHealthy)
}

// turnBook hands out each set's replicas in turn, for streams.
type turnBook struct {
	mu   sync.Mutex
	next map[string]int // by the set's first container's name
}

// take is where the next stream to the set named first, of n, starts
// looking: 0 to n-1, one further each time.
func (b *turnBook) take(first string, n int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.next == nil {
		b.next = map[string]int{}
	}
	i := b.next[first] % n
	b.next[first] = i + 1
	return i
}

// pickReplicas is the set's containers in the order a stream tries them:
// want alone if it asks for one that's there (a replica's own host port),
// else the ready ones from this turn's start, then those running but not
// ready yet, so a stream still lands somewhere while all are starting.
func (r *Runtime) pickReplicas(ctx context.Context, first string, labels map[string]string, want int) ([]engine.Workload, error) {
	names := replicaNames(first, labels)
	if want >= 1 && want <= len(names) {
		ci, err := r.Engine.Inspect(ctx, names[want-1])
		if err == nil {
			return []engine.Workload{ci}, nil
		}
		if !errors.Is(err, engine.ErrNotFound) {
			return nil, err
		}
	}
	start := r.turns.take(first, len(names))
	var ready, running []engine.Workload
	for k := range names {
		ci, err := r.Engine.Inspect(ctx, names[(start+k)%len(names)])
		switch {
		case err != nil:
		case inspectedReady(ci):
			ready = append(ready, ci)
		case ci.Running():
			running = append(running, ci)
		}
	}
	return append(ready, running...), nil
}
