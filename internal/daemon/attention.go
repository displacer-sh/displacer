package daemon

import (
	"cmp"
	"fmt"
	"regexp"
	"strings"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/instance"
)

// What needs a look, and what is in progress: the one answer the menu bar
// panel, its status item and the app's window all show, so they can't
// disagree. Pure functions of what the daemon reports, so the UI's demo
// world gives the same answers from its own state.

// Problem kinds.
const (
	ProblemDocker   = "docker"   // this computer's Docker can't be reached
	ProblemMachine  = "machine"  // a team machine is down
	ProblemInstance = "instance" // an instance failed, or services of its own stopped
)

// Problem is one thing that needs a look.
type Problem struct {
	Kind string `json:"kind"`
	// Subject is the machine, or the instance's project.
	Subject string `json:"subject"`
	// Instance and Branch say which of the project's instances: a
	// worktree's branch, or empty for the base.
	Instance string `json:"instance,omitempty"`
	Branch   string `json:"branch,omitempty"`
	// What is the short line: "unreachable", "api exited 1", "db, cache down".
	What string `json:"what"`
	// Why is the whole reason, when there is more than What says, and Fix
	// what answers it.
	Why string `json:"why,omitempty"`
	Fix string `json:"fix,omitempty"`
	// Services counts what a down machine runs.
	Services int `json:"services,omitempty"`
	// Down names an instance's stopped services.
	Down  []string  `json:"down,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

// exitCode reads a container's exit code from its Docker status.
var exitCode = regexp.MustCompile(`^Exited \((\d+)\)`)

// Attention is what needs a look: this computer's Docker, then machines,
// then instances in the daemon's order (each base before its worktrees).
// statuses are the snapshot's; stats are the machines' latest samples.
func Attention(in Info, statuses map[string]controller.Status, stats Stats) []Problem {
	out := []Problem{}
	if e := dockerError(in.Node, stats); e != "" {
		out = append(out, Problem{Kind: ProblemDocker, Subject: in.Node, What: "Docker isn't reachable", Why: e})
	}
	downAt := map[string]time.Time{}
	for _, a := range in.Agents {
		if a.Connected || a.Connecting || isHubAgent(a.Name) {
			continue
		}
		downAt[a.Name] = a.DownSince
		out = append(out, Problem{Kind: ProblemMachine, Subject: a.Name, What: "unreachable", Why: a.Why, Fix: a.Fix,
			Services: servicesOn(a.Name, in, statuses), Since: a.DownSince})
	}
	for _, p := range in.Projects {
		if pr, bad := instanceProblem(p, statuses[p.Name], downAt); bad {
			out = append(out, pr)
		}
	}
	return out
}

// isHubAgent says an agent entry is the hub ("NAME (hub)"), which isn't a
// machine of the team's.
func isHubAgent(name string) bool { return strings.HasSuffix(name, " (hub)") }

// dockerError is this computer's stats error when it says Docker can't be
// reached.
func dockerError(node string, stats Stats) string {
	for _, m := range stats.Machines {
		if m.Name != node || m.Error == "" {
			continue
		}
		l := strings.ToLower(m.Error)
		if strings.Contains(l, "docker") || strings.Contains(l, "cannot connect") {
			return m.Error
		}
	}
	return ""
}

// servicesOn counts the services of their own that instances run on a
// machine: a base's, and a worktree's forks.
func servicesOn(machine string, in Info, statuses map[string]controller.Status) int {
	n := 0
	for _, p := range in.Projects {
		overlay := p.Instance != instance.BaseName
		for _, svc := range statuses[p.Name].Services {
			if svc.Placement == machine && (!overlay || svc.Forked) {
				n++
			}
		}
	}
	return n
}

// instanceProblem says what is wrong with an instance, if anything: it
// failed, it reports errors, or services of its own are stopped that are
// not on their way. An instance that is starting, stopping or waiting is
// drawn as on its way and is never a problem.
func instanceProblem(p ProjectInfo, st controller.Status, downAt map[string]time.Time) (Problem, bool) {
	overlay := p.Instance != instance.BaseName
	pr := Problem{Kind: ProblemInstance, Subject: p.Project, Instance: p.Name}
	if overlay {
		pr.Branch = cmp.Or(p.Branch, p.Instance)
	}
	if p.State == "failed" {
		pr.What, pr.Why = cmp.Or(firstClause(p.Why), "failed"), p.Why
		return pr, true
	}
	if p.State != "up" {
		return pr, false
	}
	exited, since := "", time.Time{}
	for _, svc := range st.Services {
		if svc.Busy != "" || svc.Up() || svc.State == controller.StateWaiting || (overlay && !svc.Forked) {
			continue
		}
		pr.Down = append(pr.Down, svc.Service)
		t, machineDown := downAt[svc.Placement]
		if m := exitCode.FindStringSubmatch(svc.Status); m != nil && m[1] != "0" && exited == "" && !machineDown {
			exited = svc.Service + " exited " + m[1]
		}
		if !t.IsZero() && (since.IsZero() || t.Before(since)) {
			since = t
		}
	}
	errText := strings.Join(st.Errors, "; ")
	if len(pr.Down) == 0 && errText == "" {
		return pr, false
	}
	pr.Since, pr.Why = since, errText
	switch {
	case exited != "":
		pr.What = exited
	case len(pr.Down) > 0:
		pr.What = listOf(pr.Down, 4) + " down"
	default:
		pr.What = firstClause(errText)
	}
	return pr, true
}

// listOf joins names, at most n of them: "db, cache, olap +2".
func listOf(names []string, n int) string {
	if len(names) <= n {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:n], ", ") + fmt.Sprintf(" +%d", len(names)-n)
}

// firstClause is a reason up to its first semicolon or line break, for a
// short line; the whole reason goes in Why.
func firstClause(s string) string {
	if i := strings.IndexAny(s, ";\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
