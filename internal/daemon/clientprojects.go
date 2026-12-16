package daemon

import (
	"context"
	"net/url"
	"strconv"

	"displacer.sh/displacer/internal/controller"
)

// Up starts the project in the compose file, or adopts what already runs.
// remote names the server for services placed remote. reset drops the
// placements kept from before.
func (cl *Client) Up(ctx context.Context, file, remote string, reset bool) (controller.Status, error) {
	var st controller.Status
	return st, cl.do(ctx, "POST", "/v1/projects", map[string]any{"file": file, "remote": remote, "reset": reset}, &st)
}

// Down stops a project and forgets it.
func (cl *Client) Down(ctx context.Context, project string) error {
	return cl.do(ctx, "DELETE", "/v1/projects/"+url.PathEscape(project), nil, nil)
}

// Status reads a project's status live, not from the snapshot.
func (cl *Client) Status(ctx context.Context, project string) (controller.Status, error) {
	var st controller.Status
	return st, cl.do(ctx, "GET", "/v1/projects/"+url.PathEscape(project)+"?fresh=1", nil, &st)
}

// Place moves a service to placement ("local", "remote" or a machine).
func (cl *Client) Place(ctx context.Context, project, svc, placement string) (controller.PlaceResult, error) {
	return cl.PlaceWith(ctx, project, svc, placement, controller.PlaceOptions{})
}

// PlaceWith is Place with options, such as Fresh to leave volumes behind.
func (cl *Client) PlaceWith(ctx context.Context, project, svc, placement string, o controller.PlaceOptions) (controller.PlaceResult, error) {
	var r controller.PlaceResult
	return r, cl.do(ctx, "POST", "/v1/projects/"+url.PathEscape(project)+"/place",
		map[string]any{"service": svc, "placement": placement, "fresh": o.Fresh, "own": o.Own, "shared": o.Shared, "keepAside": o.KeepAside}, &r)
}

// Home brings a project and its worktrees' overlays to this machine, or
// every project with all; undo sends them back (see Daemon.Home).
func (cl *Client) Home(ctx context.Context, project string, all, undo bool, o controller.HomeOptions) ([]controller.HomeResult, error) {
	var r []controller.HomeResult
	return r, cl.do(ctx, "POST", "/v1/home", map[string]any{"project": project, "all": all, "undo": undo, "empty": o.Empty, "scope": o.Scope}, &r)
}

// HomePlan is what going offline would bring here for instance id's
// project, scope by scope (see Daemon.HomePlan).
func (cl *Client) HomePlan(ctx context.Context, id string) (HomePlan, error) {
	var r HomePlan
	return r, cl.do(ctx, "GET", "/v1/projects/"+url.PathEscape(id)+"/home", nil, &r)
}

// Fork gives a worktree's overlay its own copy of a service at placement.
func (cl *Client) Fork(ctx context.Context, project, svc, placement string) (controller.PlaceResult, error) {
	var r controller.PlaceResult
	return r, cl.do(ctx, "POST", "/v1/projects/"+url.PathEscape(project)+"/fork",
		map[string]string{"service": svc, "placement": placement}, &r)
}

// Unfork drops an overlay's own copy of a service, so it uses the base's
// again.
func (cl *Client) Unfork(ctx context.Context, project, svc string) error {
	return cl.do(ctx, "POST", "/v1/projects/"+url.PathEscape(project)+"/unfork",
		map[string]string{"service": svc}, nil)
}

// Sync forks the services an overlay suggests and redeploys stale forks.
func (cl *Client) Sync(ctx context.Context, project string) (controller.SyncResult, error) {
	var r controller.SyncResult
	return r, cl.do(ctx, "POST", "/v1/projects/"+url.PathEscape(project)+"/sync", map[string]string{}, &r)
}

// Advice is what displacer would change about where a project's services
// run, with reasons.
func (cl *Client) Advice(ctx context.Context, project string) ([]controller.AdviceItem, error) {
	var out struct {
		Advice []controller.AdviceItem `json:"advice"`
	}
	err := cl.do(ctx, "GET", "/v1/projects/"+url.PathEscape(project)+"/advice", nil, &out)
	return out.Advice, err
}

// Apply carries out advice items by ID ("all" for every one).
func (cl *Client) Apply(ctx context.Context, project string, ids []string) (controller.ApplyResult, error) {
	var r controller.ApplyResult
	return r, cl.do(ctx, "POST", "/v1/projects/"+url.PathEscape(project)+"/apply", map[string]any{"ids": ids}, &r)
}

// Need places a service for what someone is about to do with it (edit,
// debug, loadtest); intent "done" puts it back.
func (cl *Client) Need(ctx context.Context, project, svc, intent string) (controller.NeedResult, error) {
	var r controller.NeedResult
	return r, cl.do(ctx, "POST", "/v1/projects/"+url.PathEscape(project)+"/need",
		map[string]string{"service": svc, "intent": intent}, &r)
}

// SetOwnBase switches a base between its team's base and the person's own.
// With empty, going own doesn't copy main's databases.
func (cl *Client) SetOwnBase(ctx context.Context, project string, own, empty bool) (string, error) {
	var out struct {
		Note string `json:"note"`
	}
	err := cl.do(ctx, "POST", "/v1/projects/"+url.PathEscape(project)+"/base", map[string]bool{"own": own, "empty": empty}, &out)
	return out.Note, err
}

// PruneDatabases drops (or with dryRun lists) the base's worktree
// databases whose worktree is gone.
func (cl *Client) PruneDatabases(ctx context.Context, project string, dryRun bool) ([]controller.PrunedDatabase, error) {
	var out struct {
		Databases []controller.PrunedDatabase `json:"databases"`
	}
	q := ""
	if dryRun {
		q = "?dry_run=1"
	}
	err := cl.do(ctx, "POST", "/v1/projects/"+url.PathEscape(project)+"/databases/prune"+q, nil, &out)
	return out.Databases, err
}

// Logs is the last tail lines of a service's logs.
func (cl *Client) Logs(ctx context.Context, project, svc string, tail int) (string, error) {
	var r struct{ Logs string }
	q := url.Values{"service": {svc}, "tail": {strconv.Itoa(tail)}}
	return r.Logs, cl.do(ctx, "GET", "/v1/projects/"+url.PathEscape(project)+"/logs?"+q.Encode(), nil, &r)
}
