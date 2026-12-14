package controller

import (
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/node"
)

// Jobs (compose.Service.JobFor) run where the service that waits on them
// runs, and are forked with it: a job prepares that service's volume, and
// an instance's named volume is one per node. So a job has no placement
// of its own. plan() works it out from the parent every time, and
// reconcile writes it back so status shows where the job really runs.

// followParents sets every job's placement, and in an overlay its fork,
// to its parent's. It returns notes on jobs whose dependents are split
// across nodes: the job runs beside the first, and the others don't see
// its work. c.mu is held for writing.
func (c *Controller) followParents() []string {
	var notes []string
	for _, name := range c.proj.SortedNames() {
		s := c.proj.Services[name]
		if !s.IsJob() {
			continue
		}
		parent := c.proj.JobParent(name)
		if c.IsOverlay() {
			c.forks[name] = c.forks[parent]
		}
		pl, ok := c.placement[parent]
		if !ok || c.placement[name] == pl {
			continue
		}
		c.placement[name] = pl
		var away []string
		for _, d := range s.JobFor {
			if n := c.placement[c.proj.JobParent(d)]; n != pl {
				away = append(away, d+" on "+n)
			}
		}
		if len(away) > 0 {
			notes = append(notes, fmt.Sprintf("%s runs beside %s on %s; %s wait on it there but don't share its node",
				name, parent, pl, strings.Join(away, ", ")))
		}
	}
	return notes
}

// errJob refuses placing a job by itself.
func (c *Controller) errJob(svc string) error {
	s := c.proj.Services[svc]
	if s == nil || !s.IsJob() {
		return nil
	}
	parent := c.proj.JobParent(svc)
	return fmt.Errorf("%s is a one-shot job for %s, so it runs wherever %s does; place %s instead", svc, parent, parent, parent)
}

// Up is whether a service is where it should be: running, or a job
// that has finished.
func (s ServiceStatus) Up() bool { return s.State == "running" || s.State == node.StateDone }
