package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/marks"
)

// The machines' routes over Backend, so the app's Machines pages and the
// demo world use the same handlers as the CLI: the team's machines with
// their host marks and why a down one is down, adding and removing one,
// and draining one (moving everything of yours off it).

// DrainRequest names the machine a drain moves everything to.
type DrainRequest struct {
	To string `json:"to"`
}

// DrainResult is what a drain moved, and what it couldn't.
type DrainResult struct {
	Moved  []controller.PlaceResult `json:"moved"`
	Failed []DrainFailure           `json:"failed,omitempty"`
}

// DrainFailure is a service a drain couldn't move, and why.
type DrainFailure struct {
	Instance string `json:"instance"`
	Service  string `json:"service"`
	Error    string `json:"error"`
}

// machineRoutes registers the machines' routes, and /app/v1/marks: each
// service's mark by instance and service, for the views that list
// services from the snapshot's statuses (Machines, a machine's page).
func machineRoutes(mux *http.ServeMux, b Backend) {
	get(mux, "/v1/machines", func(*http.Request) (any, error) { return machineList(b) })
	post(mux, "/v1/machines/offer", func(ctx context.Context, in MachineOffer) (any, error) {
		return b.OfferMachine(ctx, in.Name, in.Addr, in.Code)
	})
	post(mux, "/v1/machines/confirm", func(ctx context.Context, in MachineTagRequest) (any, error) {
		return b.ConfirmMachine(ctx, in.Name, in.Tags)
	})
	post(mux, "/v1/machines/cancel", func(_ context.Context, in nameRequest) (any, error) {
		b.CancelMachine(in.Name)
		return nil, nil
	})
	post(mux, "/v1/machines/rm", func(ctx context.Context, in nameRequest) (any, error) {
		return nil, b.RemoveMachine(ctx, in.Name)
	})
	get(mux, "/app/v1/marks", func(*http.Request) (any, error) {
		out := map[string]map[string]marks.Mark{}
		for id, st := range b.Snapshot().Statuses() {
			out[id] = map[string]marks.Mark{}
			for _, svc := range st.Services {
				out[id][svc.Service] = marks.Service(svc)
			}
		}
		return out, nil
	})
	mux.HandleFunc("POST /v1/machines/{name}/drain", func(w http.ResponseWriter, r *http.Request) {
		var in DrainRequest
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, nil, err)
			return
		}
		res, err := Drain(r.Context(), b, r.PathValue("name"), in.To)
		writeJSON(w, res, err)
	})
}

// machineList is the team's machines, each with its host mark and, while
// it is down, why and what fixes it.
func machineList(b Backend) ([]MachineView, error) {
	ms, err := b.WebMachines()
	if err != nil {
		return nil, err
	}
	agents := map[string]AgentInfo{}
	for _, a := range b.Info().Agents {
		agents[a.Name] = a
	}
	for i, m := range ms {
		a := agents[m.Name]
		ms[i].Host = a.Host
		if ms[i].Host == "" {
			ms[i].Host = b.HostOf(m.Name)
		}
		if !a.Connected && !a.Connecting {
			ms[i].Why, ms[i].Fix = a.Why, a.Fix
		}
	}
	return ms, nil
}

// Drain moves every service of yours on machine to another: a base's
// services there, and a worktree's own copies (its other services are the
// base's). It goes on past a service that fails to move and says which.
func Drain(ctx context.Context, b Backend, machine, to string) (DrainResult, error) {
	out := DrainResult{Moved: []controller.PlaceResult{}}
	in := b.Info()
	local := func(n string) string {
		if n == "local" {
			return in.Node
		}
		return n
	}
	machine, to = local(machine), local(to)
	nodes := []string{in.Node}
	for _, a := range in.Agents {
		if !isHubAgent(a.Name) {
			nodes = append(nodes, a.Name)
		}
	}
	switch {
	case to == "":
		return out, errors.New("say which machine to move to")
	case to == machine:
		return out, fmt.Errorf("everything is on %s already", to)
	case !slices.Contains(nodes, machine):
		return out, errors.Join(ErrNotFound, fmt.Errorf("no machine named %s", machine))
	case !slices.Contains(nodes, to):
		return out, fmt.Errorf("no machine named %s", to)
	}
	for _, j := range drainJobs(b.Snapshot().Statuses(), machine) {
		res, err := b.PlaceWith(ctx, j.id, j.svc, to, controller.PlaceOptions{})
		if err != nil {
			out.Failed = append(out.Failed, DrainFailure{Instance: j.id, Service: j.svc, Error: err.Error()})
			continue
		}
		out.Moved = append(out.Moved, res)
	}
	return out, nil
}

// drainJob is one service a drain moves: instance id's svc.
type drainJob struct{ id, svc string }

// drainJobs are the services of yours placed on machine, bases first,
// then by instance and service.
func drainJobs(statuses map[string]controller.Status, machine string) []drainJob {
	var jobs []drainJob
	for id, st := range statuses {
		for _, svc := range st.Services {
			if svc.Placement != machine || (st.Base != "" && !svc.Forked) {
				continue
			}
			jobs = append(jobs, drainJob{id, svc.Service})
		}
	}
	sort.Slice(jobs, func(i, j int) bool {
		a, b := jobs[i], jobs[j]
		ab, bb := statuses[a.id].Base == "", statuses[b.id].Base == ""
		if ab != bb {
			return ab
		}
		if a.id != b.id {
			return a.id < b.id
		}
		return a.svc < b.svc
	})
	return jobs
}

// Drain moves everything of yours on a machine to another (the CLI's
// `machine drain`).
func (cl *Client) Drain(ctx context.Context, machine, to string) (DrainResult, error) {
	var out DrainResult
	return out, cl.do(ctx, "POST", "/v1/machines/"+url.PathEscape(machine)+"/drain", DrainRequest{To: to}, &out)
}
