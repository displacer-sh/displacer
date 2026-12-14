package daemon

import (
	"time"

	"displacer.sh/displacer/internal/controller"
)

// Overall states, as the menu bar's status item draws them. "down" (no
// daemon) is the client's to say, since a daemon that answers isn't.
const (
	LiveIdle    = "idle"
	LiveWorking = "live"
	LiveProblem = "problem"
)

// Work is something in progress on an instance: it is starting or
// stopping, or a service is moving, building or syncing.
type Work struct {
	Instance string `json:"instance"`
	// Doing is the instance's state (starting, stopping) or a service's
	// Busy ("moving", "building", …).
	Doing string `json:"doing"`
	// Service is the busy service, when it is one service's work.
	Service string `json:"service,omitempty"`
	// Agent is the coding agent attached to the instance, by its client's
	// name; empty when none is.
	Agent string `json:"agent,omitempty"`
}

// Live is the daemon's overall state: what the status item draws, the
// work in progress, how many problems Attention lists, and how old the
// snapshot behind it is.
type Live struct {
	State    string    `json:"state"`
	Work     []Work    `json:"work"`
	Problems int       `json:"problems"`
	HubDown  bool      `json:"hubDown,omitempty"`
	AsOf     time.Time `json:"asOf,omitzero"`
}

// LiveOf works out Live from what the daemon reports and Attention's
// problems. Each instance gives at most one Work: its own state first,
// else its first busy service.
func LiveOf(in Info, statuses map[string]controller.Status, problems []Problem, asOf time.Time) Live {
	l := Live{Work: []Work{}, Problems: len(problems), AsOf: asOf}
	agents := map[string]string{}
	for _, a := range in.CodingAgents {
		if a.Instance != "" && agents[a.Instance] == "" {
			agents[a.Instance] = a.Client
		}
	}
	for _, a := range in.Agents {
		if isHubAgent(a.Name) && !a.Connected && !a.Connecting {
			l.HubDown = true
		}
	}
	for _, p := range in.Projects {
		w := Work{Instance: p.Name, Agent: agents[p.Name]}
		switch p.State {
		case "starting", "stopping":
			w.Doing = p.State
		default:
			for _, svc := range statuses[p.Name].Services {
				if svc.Busy != "" {
					w.Doing, w.Service = svc.Busy, svc.Service
					break
				}
			}
		}
		if w.Doing != "" {
			l.Work = append(l.Work, w)
		}
	}
	switch {
	case l.Problems > 0 || l.HubDown:
		l.State = LiveProblem
	case len(l.Work) > 0:
		l.State = LiveWorking
	default:
		l.State = LiveIdle
	}
	return l
}
