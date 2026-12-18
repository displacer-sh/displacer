package daemon

import (
	"context"
	"net/http"

	"displacer.sh/displacer/internal/trust"
)

// RepoRequest signs which Branch of the GitHub repo Repo ("owner/name")
// the machines with any of Tags keep checked out, or every machine when
// Tags is empty. Removing a repo needs only Repo.
type RepoRequest struct {
	Repo   string
	Branch string
	Tags   []string
}

// repoRoutes serves the team's signed repo records.
func (d *Daemon) repoRoutes(mux *http.ServeMux) {
	get(mux, "/v1/team/repos", func(*http.Request) (any, error) { return d.dev.Repos() })
	post(mux, "/v1/team/repos/set", func(ctx context.Context, in RepoRequest) (any, error) {
		return nil, d.dev.SetRepo(ctx, in.Repo, in.Branch, in.Tags)
	})
	post(mux, "/v1/team/repos/rm", func(ctx context.Context, in RepoRequest) (any, error) {
		return nil, d.dev.RemoveRepo(ctx, in.Repo)
	})
}

// Repos lists the repos the team's machines keep checked out.
func (cl *Client) Repos(ctx context.Context) ([]trust.Repo, error) {
	var out []trust.Repo
	return out, cl.do(ctx, "GET", "/v1/team/repos", nil, &out)
}

// SetRepo signs a repo record.
func (cl *Client) SetRepo(ctx context.Context, in RepoRequest) error {
	return cl.do(ctx, "POST", "/v1/team/repos/set", in, nil)
}

// RemoveRepo signs a repo's removal.
func (cl *Client) RemoveRepo(ctx context.Context, repo string) error {
	return cl.do(ctx, "POST", "/v1/team/repos/rm", RepoRequest{Repo: repo}, nil)
}
