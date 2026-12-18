package node

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/engine"
)

// restartLimit is how many restarts make a container one that keeps
// restarting rather than one still coming up. Docker waits 100ms before
// the first restart and doubles the wait each time, so eight is about half
// a minute of crashing: past a service that exits until a database started
// beside it listens, and well short of the ready timeout.
const restartLimit = 8

// keepsRestarting reports whether ci is waiting out its restart policy's
// delay after a crash, having crashed restartLimit times or more.
func keepsRestarting(ci engine.Workload) bool {
	return ci.State == engine.StateRestarting && ci.Restarts >= restartLimit
}

// restartError says that ci keeps restarting, with the line of its log
// most likely to say why.
func (r *Runtime) restartError(ctx context.Context, ci engine.Workload) error {
	who := ci.Labels[LabelService]
	if who == "" {
		who = ci.Name
	} else if n := replicasIn(ci.Labels); n > 1 {
		who = fmt.Sprintf("%s (replica %d of %d)", who, replicaIn(ci.Labels), n)
	}
	msg := fmt.Sprintf("%s keeps restarting (%d restarts)", who, ci.Restarts)
	id := ci.ID
	if id == "" {
		id = ci.Name
	}
	if logs, err := r.Engine.Logs(ctx, id, 30); err == nil {
		if line := tellingLine(logs); line != "" {
			msg += ": " + line
		}
	}
	return errors.New(msg)
}

// tellingLine is the last line of logs that reads as an error, else its
// last line that isn't blank, cut to a readable length.
func tellingLine(logs string) string {
	lines := strings.Split(strings.ReplaceAll(logs, "\r\n", "\n"), "\n")
	slices.Reverse(lines)
	last := ""
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if last == "" {
			last = l
		}
		low := strings.ToLower(l)
		if strings.Contains(low, "error") || strings.Contains(low, "fatal") || strings.Contains(low, "panic") {
			return cut(l)
		}
	}
	return cut(last)
}

// cut shortens s to 200 runes.
func cut(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}
