package node

import (
	"context"
	"fmt"
	"strings"
	"time"

	"displacer.sh/displacer/internal/engine"
)

// LabelJob marks a job's container. The package doc's "Jobs" section says
// how jobs differ from services.
const LabelJob = "io.displacer.job"

// StateDone is the state Status gives a job that exited 0.
const StateDone = "done"

// isJob reports whether labels mark a job.
func isJob(labels map[string]string) bool { return labels[LabelJob] == "true" }

// jobDone is whether a listed container is a job that exited 0. A list
// carries no exit code, only Docker's "Exited (0) 2 minutes ago".
func jobDone(c engine.Workload) bool {
	return isJob(c.Labels) && c.State == engine.StateExited && strings.HasPrefix(c.Status, "Exited (0)")
}

// waitDone waits for a job to exit: nil for 0, an error naming the code
// for anything else.
func (r *Runtime) waitDone(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, r.opts.ReadyTimeout)
	defer cancel()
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
