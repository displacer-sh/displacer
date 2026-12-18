package trust

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Repo record kinds. An admin signs which GitHub repos the team's machines
// keep checkouts of, and of which branch. A machine fetches only what these
// records name, from the address it works out from the name, so a hub that
// hands out tokens can't point it at another repo or another host.
const (
	KindRepoSet    = "repo.set"
	KindRepoRemove = "repo.remove"
)

// ReposSince is the first release that reads repo records. A build before
// it stops reading the team's log at the first one, so a device signs one
// only once the team's minimum build is at least this.
const ReposSince = "0.4.0"

// RepoSetBody lets machines keep a checkout of a repo's branch, or changes
// which branch or machines.
type RepoSetBody struct {
	// Repo is the GitHub repo's full name, "owner/name" (see [ValidRepo]).
	Repo string `json:"repo"`
	// Branch is the branch to keep checked out (see [ValidBranch]).
	Branch string `json:"branch"`
	// MachineTags says which machines keep it: those with any of these
	// tags, or every machine when it's empty.
	MachineTags []string `json:"machineTags"`
}

// RepoRemoveBody stops machines fetching a repo. Checkouts already on disk
// stay until someone removes them.
type RepoRemoveBody struct {
	Repo string `json:"repo"`
}

// GitHubAppEnv is the environment that holds the team's own GitHub App: its
// ID and private key, sealed to the machines that keep checkouts. Only
// displacer opens it, on a machine, to mint that machine's tokens. No
// container ever gets it (see [AgentOnlyEnv]), and the hub never sees it.
const GitHubAppEnv = "github.app"

// AgentOnlyEnv reports whether env is one only displacer itself opens on a
// machine, never handed to a container whatever the policy grants.
func AgentOnlyEnv(env string) bool { return env == GitHubAppEnv }

// Repo is a repo as its latest repo.set record describes it. Its fields
// mean what [RepoSetBody]'s do.
type Repo struct {
	Repo        string   `json:"repo"`
	Branch      string   `json:"branch"`
	MachineTags []string `json:"machineTags"`
}

// For reports whether a machine with tags keeps this repo.
func (r Repo) For(tags []string) bool {
	return len(r.MachineTags) == 0 || slices.ContainsFunc(r.MachineTags, func(t string) bool { return slices.Contains(tags, t) })
}

func (r Repo) clone() Repo { r.MachineTags = slices.Clone(r.MachineTags); return r }

// repoRE matches GitHub's owner and repo name characters and lengths.
var repoRE = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)

// ValidRepo reports whether s is a GitHub repo's full name, "owner/name".
// A name ending in "." is refused, which also rules out "." and "..", so a
// repo's name is always safe as a directory and in a URL path.
func ValidRepo(s string) bool { return repoRE.MatchString(s) && s[len(s)-1] != '.' }

// branchRE is the first check on a branch name: no leading dash or slash,
// nothing a shell or refspec would read specially.
var branchRE = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/-]{0,199}$`)

// ValidBranch reports whether b is a branch name that can't be read as an
// option or escape refs/heads.
func ValidBranch(b string) bool {
	return branchRE.MatchString(b) && !strings.Contains(b, "..") && !strings.HasSuffix(b, ".lock") &&
		!strings.HasSuffix(b, "/") && !strings.Contains(b, "//")
}

// Validate checks the body's fields on their own.
func (b RepoSetBody) Validate() error {
	if !ValidRepo(b.Repo) {
		return fmt.Errorf("repo %q is not owner/name", b.Repo)
	}
	if !ValidBranch(b.Branch) {
		return fmt.Errorf("branch %q is not a plain branch name", b.Branch)
	}
	return checkTags(b.MachineTags)
}

// Validate checks the body's fields on their own.
func (b RepoRemoveBody) Validate() error {
	if !ValidRepo(b.Repo) {
		return fmt.Errorf("repo %q is not owner/name", b.Repo)
	}
	return nil
}

// repoKey is how repos are keyed: GitHub's names ignore case.
func repoKey(repo string) string { return strings.ToLower(repo) }

// applyRepoSet adds or changes a repo, signed by an admin or the root key.
func applyRepoSet(s *State, r Record, g signer) (func(), error) {
	b, err := decode[RepoSetBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	repo := Repo{Repo: b.Repo, Branch: b.Branch, MachineTags: slices.Clone(b.MachineTags)}
	return func() { s.repos[repoKey(b.Repo)] = repo }, nil
}

// applyRepoRemove removes a repo, signed by an admin or the root key.
func applyRepoRemove(s *State, r Record, g signer) (func(), error) {
	b, err := decode[RepoRemoveBody](r)
	if err != nil {
		return nil, err
	}
	if !g.mayAdmin() {
		return nil, notAllowed(r, "an admin")
	}
	if _, ok := s.repos[repoKey(b.Repo)]; !ok {
		return nil, invalid(r, "no repo %s", b.Repo)
	}
	return func() { delete(s.repos, repoKey(b.Repo)) }, nil
}

// Repo finds a repo by its full name, ignoring case.
func (s *State) Repo(name string) (Repo, bool) {
	r, ok := s.repos[repoKey(name)]
	return r.clone(), ok
}

// Repos lists the repos, sorted by name.
func (s *State) Repos() []Repo {
	return sortedValues(s.repos, Repo.clone, func(r Repo) string { return repoKey(r.Repo) })
}
