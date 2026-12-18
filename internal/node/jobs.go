package node

import (
	"context"
	"fmt"
	"strings"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// LabelJob marks a job's container. The package doc's "Jobs" section says
// how jobs differ from services.
const LabelJob = "io.displacer.job"

// LabelRestart is a service container's compose restart policy
// (wire.ServiceSpec.Restart), absent for unless-stopped.
const LabelRestart = "io.displacer.restart"

// unsupportedRestart is what an engine lists in Caps.Unsupported when it
// restarts every service whatever its restart policy says.
const unsupportedRestart = "restart"

// StateDone is the state Status gives a job, or a service that runs
// once, that exited 0.
const StateDone = "done"

// isJob reports whether labels mark a job.
func isJob(labels map[string]string) bool { return labels[LabelJob] == "true" }

// runsOnce reports whether labels mark a container that stays exited once
// it exits 0: a job, or a service whose restart policy is no or
// on-failure. It's done then, never asleep, so it's never put to sleep,
// woken or started again but by the laptop.
func runsOnce(labels map[string]string) bool {
	return isJob(labels) || wire.RunsOnce(labels[LabelRestart])
}

// finished is whether a listed container runs once and exited 0. A list
// carries no exit code, only Docker's "Exited (0) 2 minutes ago".
func finished(c engine.Workload) bool {
	return runsOnce(c.Labels) && c.State == engine.StateExited && strings.HasPrefix(c.Status, "Exited (0)")
}

// finishedNow is finished for an inspected container, which carries its
// exit code.
func finishedNow(ci engine.Workload) bool {
	return runsOnce(ci.Labels) && ci.State == engine.StateExited && ci.ExitCode == 0
}

// waitDone waits for a job to exit: nil for 0, an error naming the code
// for anything else. It waits as long as the job runs, as compose waits
// for service_completed_successfully: the ready timeout is for a service
// that should be listening, and a job's work takes as long as it takes.
// Only ctx ends it early.
func (r *Runtime) waitDone(ctx context.Context, id string) error {
	for {
		ci, err := r.Engine.Inspect(ctx, id)
		if err != nil {
			return err
		}
		name := ci.Name
		if ci.Stopped() {
			if ci.ExitCode == 0 {
				return nil
			}
			return fmt.Errorf("%s exited with code %d", name, ci.ExitCode)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s didn't finish: %w", name, ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// engineRestart is a spec's restart policy as the engine takes it. A
// policy the laptop sent that this build can't read restarts the
// service unless it's stopped, as a node without restart policies does.
func engineRestart(policy string) engine.Restart {
	name, limit, err := wire.ParseRestart(policy)
	if err != nil || name == wire.RestartUnlessStopped {
		return engine.Restart{}
	}
	return engine.Restart{Policy: name, MaxRetries: limit}
}
