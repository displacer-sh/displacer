package mcp

import (
	"context"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/controller"
)

func (t tools) status(ctx context.Context, proj string, _ statusArgs) (string, error) {
	st, err := t.cl.Status(ctx, proj)
	if err != nil {
		return "", err
	}
	return formatStatus(st), nil
}

func (t tools) place(ctx context.Context, proj string, a placeArgs) (string, error) {
	r, err := t.cl.Place(ctx, proj, a.Service, a.Placement)
	if err != nil {
		return "", err
	}
	return jsonText(r), nil
}

// offline brings every service home, the way `displacer offline` does.
func (t tools) offline(ctx context.Context, proj string, _ statusArgs) (string, error) {
	r, err := t.cl.Home(ctx, proj, false, false, controller.HomeOptions{})
	if err != nil {
		return "", err
	}
	return jsonText(r), nil
}

// online sends the services offline brought home back to their servers.
func (t tools) online(ctx context.Context, proj string, _ statusArgs) (string, error) {
	r, err := t.cl.Home(ctx, proj, false, true, controller.HomeOptions{})
	if err != nil {
		return "", err
	}
	return jsonText(r), nil
}

// redeploy places a service where it already runs, which rebuilds and
// restarts it.
func (t tools) redeploy(ctx context.Context, proj string, a serviceArgs) (string, error) {
	st, err := t.cl.Status(ctx, proj)
	if err != nil {
		return "", err
	}
	for _, s := range st.Services {
		if s.Service == a.Service {
			r, err := t.cl.Place(ctx, proj, a.Service, s.Placement)
			if err != nil {
				return "", err
			}
			return jsonText(r), nil
		}
	}
	return "", fmt.Errorf("unknown service %q", a.Service)
}

// fork forks a service and adds its new localhost routes and URL to the
// result's notes, since a fork's ports differ from the base's. The notes
// are extra, so a failure to read status doesn't fail the fork.
func (t tools) fork(ctx context.Context, proj string, a forkArgs) (string, error) {
	r, err := t.cl.Fork(ctx, proj, a.Service, a.Placement)
	if err != nil {
		return "", err
	}
	if st, err := t.cl.Status(ctx, proj); err == nil {
		for _, s := range st.Services {
			if s.Service == a.Service && len(s.Published) > 0 {
				r.Notes = append(r.Notes, "routes: "+strings.Join(s.Published, ", "))
			}
			if s.Service == a.Service && s.URL != "" {
				r.Notes = append(r.Notes, "http: "+s.URL)
			}
		}
	}
	return jsonText(r), nil
}

func (t tools) unfork(ctx context.Context, proj string, a serviceArgs) (string, error) {
	if err := t.cl.Unfork(ctx, proj, a.Service); err != nil {
		return "", err
	}
	return a.Service + " now uses the base's copy", nil
}

func (t tools) sync(ctx context.Context, proj string, _ statusArgs) (string, error) {
	r, err := t.cl.Sync(ctx, proj)
	if err != nil {
		return "", err
	}
	return jsonText(r), nil
}

func (t tools) logs(ctx context.Context, proj string, a logsArgs) (string, error) {
	return t.cl.Logs(ctx, proj, a.Service, a.Tail)
}
