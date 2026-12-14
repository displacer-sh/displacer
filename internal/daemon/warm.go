package daemon

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"displacer.sh/displacer/internal/controller"
)

// Warming images in the background: when a project comes up, this machine pulls (or builds) the images it lacks for
// working offline, and each connected agent pulls the project's registry
// images. One job runs at a time, after everything else the daemon does
// for the project: it is never what a command waits for. An agent that
// links up again is warmed again, since it may have been offline or pruned.

// warmTimeout bounds one job: one instance's images on one node.
const warmTimeout = 15 * time.Minute

// warmJob is one instance's images on one node ("" for this machine).
type warmJob struct {
	id   string // the instance
	node string
}

// warmer is the queue of warm jobs.
type warmer struct {
	mu      sync.Mutex
	queue   []warmJob
	pending map[warmJob]bool
	old     map[string]bool // agents that predate warming: skipped until they relink
	wake    chan struct{}
}

// newWarmer is an empty queue.
func newWarmer() warmer {
	return warmer{pending: map[warmJob]bool{}, old: map[string]bool{}, wake: make(chan struct{}, 1)}
}

// add queues jobs not already waiting.
func (w *warmer) add(jobs ...warmJob) {
	w.mu.Lock()
	for _, j := range jobs {
		if !w.pending[j] && !w.old[j.node] {
			w.pending[j] = true
			w.queue = append(w.queue, j)
		}
	}
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// next takes the first job, if any.
func (w *warmer) next() (warmJob, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.queue) == 0 {
		return warmJob{}, false
	}
	j := w.queue[0]
	w.queue = w.queue[1:]
	delete(w.pending, j)
	return j, true
}

// warmProject queues an instance's images: this machine first, then
// every connected agent.
func (d *Daemon) warmProject(id string) {
	jobs := []warmJob{{id: id}}
	for _, a := range d.connectedAgents() {
		jobs = append(jobs, warmJob{id: id, node: a})
	}
	d.warm.add(jobs...)
}

// warmAgent queues every running instance's images on an agent that just
// linked up. It may have been redeployed, so an agent once found too old
// to warm is tried again.
func (d *Daemon) warmAgent(name string) {
	d.warm.mu.Lock()
	delete(d.warm.old, name)
	d.warm.mu.Unlock()
	var jobs []warmJob
	for _, id := range d.upProjects() {
		jobs = append(jobs, warmJob{id: id, node: name})
	}
	d.warm.add(jobs...)
}

// warmLoop runs warm jobs one at a time until ctx ends.
func (d *Daemon) warmLoop(ctx context.Context) {
	for {
		for j, ok := d.warm.next(); ok; j, ok = d.warm.next() {
			if ctx.Err() != nil {
				return
			}
			d.runWarm(ctx, j)
		}
		select {
		case <-d.warm.wake:
		case <-ctx.Done():
			return
		}
	}
}

// runWarm runs one job, unless its instance went down meanwhile. An agent
// too old to warm is skipped until it links up again.
func (d *Daemon) runWarm(ctx context.Context, j warmJob) {
	ctl, err := d.controller(j.id)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, warmTimeout)
	defer cancel()
	if j.node == "" {
		err = ctl.KeepHere(ctx)
	} else {
		err = ctl.WarmOn(ctx, j.node)
	}
	switch {
	case err == nil:
	case errors.Is(err, controller.ErrUnsupported):
		d.warm.mu.Lock()
		d.warm.old[j.node] = true
		d.warm.mu.Unlock()
		d.log.Info("agent predates warming images; redeploy it to warm it", "agent", j.node)
	default:
		d.log.Info("warming images", "instance", j.id, "node", j.node, "err", err)
	}
}

// connectedAgents is the servers linked now, sorted.
func (d *Daemon) connectedAgents() []string {
	agents, err := d.servers()
	if err != nil {
		return nil
	}
	var out []string
	for name := range agents {
		if d.mesh != nil && (nodes{d}).Info(name).Connected {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// upProjects is the instances that are up, sorted.
func (d *Daemon) upProjects() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []string
	for id, p := range d.projects {
		if p.state == "up" && p.ctl != nil {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}
