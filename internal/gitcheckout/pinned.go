package gitcheckout

import (
	"context"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/wire"
)

// GitHub is where pinned repos are fetched from.
const GitHub = "https://github.com/"

// Pin is a repo a machine keeps checked out, and the branch, as the team's
// signed records name them.
type Pin struct {
	Repo   string
	Branch string
}

// TokenSource hands out a short-lived token that may read one repo. On a
// team's server it mints them itself with the team's own GitHub App. It
// must keep tokens out of its errors and logs.
type TokenSource interface {
	Token(ctx context.Context, repo string) (wire.RepoToken, error)
}

// Pinned is a [Source] that fetches only what Pins lists, and only from
// Base. Only the token in Tokens' answer counts: a token for another repo
// is refused, and the clone URL and branch come from the pin. So whatever
// hands out tokens can't point a machine at another repo, host or branch.
type Pinned struct {
	// Tokens hands out tokens.
	Tokens TokenSource
	// Pins lists what this machine keeps. An error stops the sync, the
	// way a failed Repos does.
	Pins func() ([]Pin, error)
	// Base is the https site and path prefix a repo's name is appended
	// to. Empty means [GitHub].
	Base string
}

// Repos lists the pinned repos. There are no announced heads: the Manager
// asks the remote for each branch's tip on every poll.
func (p Pinned) Repos(context.Context) ([]wire.RepoHead, error) {
	pins, err := p.Pins()
	if err != nil {
		return nil, err
	}
	out := make([]wire.RepoHead, 0, len(pins))
	for _, pin := range pins {
		out = append(out, wire.RepoHead{Repo: pin.Repo, Branch: pin.Branch})
	}
	return out, nil
}

// Token gets a token for a pinned repo from Tokens and sets where and what
// to fetch from the pin. A repo that isn't pinned gets no token.
func (p Pinned) Token(ctx context.Context, repo string) (wire.RepoToken, error) {
	pin, err := p.pin(repo)
	if err != nil {
		return wire.RepoToken{}, err
	}
	tok, err := p.Tokens.Token(ctx, pin.Repo)
	if err != nil {
		return wire.RepoToken{}, err
	}
	if !strings.EqualFold(tok.Repo, pin.Repo) {
		return wire.RepoToken{}, fmt.Errorf("asked for a token for %s and got one for another repo", pin.Repo)
	}
	base := cmpStr(p.Base, GitHub)
	tok.Repo, tok.Branch, tok.CloneURL = pin.Repo, pin.Branch, strings.TrimSuffix(base, "/")+"/"+pin.Repo+".git"
	return tok, nil
}

// pin finds repo among the pins, ignoring case.
func (p Pinned) pin(repo string) (Pin, error) {
	pins, err := p.Pins()
	if err != nil {
		return Pin{}, err
	}
	for _, pin := range pins {
		if strings.EqualFold(pin.Repo, repo) {
			return pin, nil
		}
	}
	return Pin{}, fmt.Errorf("%s isn't one of this team's repos for this machine", repo)
}
