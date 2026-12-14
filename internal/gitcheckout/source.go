package gitcheckout

import (
	"context"

	"displacer.sh/displacer/internal/wire"
)

// Source is where a [Manager] learns which repos it may fetch and gets a
// token to fetch each one. It's the package's extension point: an agent
// that joined a hub uses one that asks the hub over the tunnel, and a hub
// with no way to mint tokens lists no repos, so the agent keeps no
// checkouts. Another source, such as a fixed list with a personal token,
// only has to meet the contract below.
//
// The Manager calls a Source from the goroutine running [Manager.Run],
// one call at a time, or from whatever goroutine calls [Manager.SyncAll]
// or [Manager.Update] directly. It holds no lock of its own during a call,
// so a Source may call the Manager's read methods. Each call should
// return promptly once ctx ends.
//
// A Source must keep tokens out of its errors and logs. The Manager logs
// and returns its errors as they are.
type Source interface {
	// Repos lists the repos this agent may fetch, each as "owner/name"
	// with the head of its default branch if known. The Manager calls it
	// at start and then every Options.Poll. If it fails, nothing is
	// updated and the Manager asks again after Options.Retry. The heads
	// are hints only. A repo that drops off the list keeps its checkout.
	Repos(ctx context.Context) ([]wire.RepoHead, error)

	// Token returns a short-lived token that may read repo, with where
	// and what to fetch. The Manager asks for a fresh one before every
	// update of a repo, so it never keeps one. It refuses the answer, and
	// leaves the checkout as it was, unless the answer's Repo names repo
	// (ignoring case) and passes [ValidRepo], and its Branch is a plain
	// branch name: the repo's default branch. The token is sent only when
	// CloneURL is https, and only to that URL's site. An empty Token
	// fetches without one. An error skips this repo until the next poll
	// or announcement.
	Token(ctx context.Context, repo string) (wire.RepoToken, error)
}
