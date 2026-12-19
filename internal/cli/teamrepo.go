package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/daemon"
)

// newTeamRepoCmd is `displacer team repo`: the GitHub repos the team's
// machines keep checked out, as signed records.
func newTeamRepoCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "repo",
		Short: "Show or set which GitHub repos your servers keep checked out",
		Long: `Your servers keep a checkout of a repo's branch only when an admin has
signed it into the team's log. A server fetches the repo from github.com
by the name signed here, on the branch signed here, with read tokens it
makes itself from the team's GitHub App (displacer team github create).
No hub or control plane takes part, so neither can point a server at
another repo, branch or host.

Servers run displacer 0.4.0 or newer to read these records. Set the
team's minimum build to 0.4.0 first (displacer team min-build 0.4.0).

  displacer team repo                                  list them
  displacer team repo set acme/api --branch main       on every server
  displacer team repo set acme/api --tag base          on servers tagged base
  displacer team repo rm acme/api                      stop fetching it`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return listRepos(cmd.Context(), e) },
	}
	var branch string
	var tags []string
	set := &cobra.Command{
		Use:   "set OWNER/NAME",
		Short: "Sign which branch of a repo your servers keep checked out",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			if err := cl.SetRepo(cmd.Context(), daemon.RepoRequest{Repo: args[0], Branch: branch, Tags: tags}); err != nil {
				return err
			}
			who := "every server keeps"
			if len(tags) > 0 {
				who = "servers " + serversFor(tags) + " keep"
			}
			fmt.Printf("%s: %s %s checked out\n", args[0], who, branch)
			return nil
		},
	}
	set.Flags().StringVar(&branch, "branch", "main", "the branch to keep checked out")
	set.Flags().StringSliceVar(&tags, "tag", nil, "only servers with this tag (repeat for more); every server when none")
	rm := &cobra.Command{
		Use:   "rm OWNER/NAME",
		Short: "Stop your servers fetching a repo",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := e.ensured()
			if err != nil {
				return err
			}
			if err := cl.RemoveRepo(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Printf("%s: servers stop fetching it; checkouts already on disk stay\n", args[0])
			return nil
		},
	}
	cmd.AddCommand(set, rm)
	return cmd
}

// listRepos prints the team's repo records.
func listRepos(ctx context.Context, e *env) error {
	cl, err := e.ensured()
	if err != nil {
		return err
	}
	repos, err := cl.Repos(ctx)
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		fmt.Println("no repos; `displacer team repo set OWNER/NAME` adds one")
		return nil
	}
	t := newTable("REPO", "BRANCH", "SERVERS")
	for _, r := range repos {
		t.row(r.Repo, r.Branch, serversFor(r.MachineTags))
	}
	return t.flush()
}

// serversFor says which servers tags select.
func serversFor(tags []string) string {
	if len(tags) == 0 {
		return "every server"
	}
	return "tagged " + strings.Join(tags, ", ")
}
