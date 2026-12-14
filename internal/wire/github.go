package wire

import (
	"log/slog"
	"time"
)

// GitHub App methods, between an agent and the hub that holds the App's
// key. Only the hub holds the key; agents get short-lived tokens for single
// repos from it. Added with the App: an older hub answers "unknown method"
// and an older agent refuses MRepoMoved, so the hub and its agents must run
// the same build.
const (
	// MRepoToken: agent -> hub, RepoTokenParams -> RepoToken. A read-only
	// installation token for one repo the agent may fetch.
	MRepoToken = "repoToken"
	// MRepos: agent -> hub, no params -> []RepoHead. The repos the agent
	// may fetch, with their default branch's last known head.
	MRepos = "repos"
	// MRepoMoved: hub -> agent, RepoHead. A repo's default branch moved.
	// A hint only: the agent asks GitHub where the branch is.
	MRepoMoved = "repoMoved"
)

// RepoTokenParams asks for a token for one repo, "owner/name".
type RepoTokenParams struct {
	Repo string `json:"repo"`
}

// RepoToken is a short-lived, read-only installation token scoped to one
// repo, and where to fetch it from. It goes from the hub to an agent and
// nowhere else: never to a laptop, never into a log.
type RepoToken struct {
	Repo      string    `json:"repo"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
	CloneURL  string    `json:"cloneURL"`
	Branch    string    `json:"branch"` // the repo's default branch
}

// LogValue keeps the token out of logs.
func (t RepoToken) LogValue() slog.Value {
	return slog.GroupValue(slog.String("repo", t.Repo), slog.Time("expiresAt", t.ExpiresAt),
		slog.String("branch", t.Branch))
}

// String keeps the token out of %v.
func (t RepoToken) String() string {
	return "RepoToken{" + t.Repo + " until " + t.ExpiresAt.String() + "}"
}

// RepoHead is where a repo's default branch is: SHA, if known.
type RepoHead struct {
	Repo   string `json:"repo"`
	Branch string `json:"branch,omitempty"`
	SHA    string `json:"sha,omitempty"`
}
