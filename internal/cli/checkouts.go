package cli

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"displacer.sh/displacer/internal/gitcheckout"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// agentCheckouts makes an agent's checkout manager, which asks the hub
// it joined for repos and tokens, and the RPC the hub calls when a branch
// moves.
func agentCheckouts(e *env, o agentOpts, m **mesh.Mesh) (*gitcheckout.Manager, map[string]mesh.RPC) {
	repos := gitcheckout.New(gitcheckout.Options{Dir: filepath.Join(o.stateDir, "repos"), Source: hubSource{m},
		Poll: e.cfg.Agent.RepoPoll, Retry: time.Minute, Protocols: e.cfg.Agent.GitProtocols, Log: e.log})
	moved := func(_ context.Context, _ *tunnel.Peer, params json.RawMessage) (any, error) {
		var h wire.RepoHead
		if err := json.Unmarshal(params, &h); err != nil {
			return nil, err
		}
		repos.Moved(h)
		return nil, nil
	}
	return repos, map[string]mesh.RPC{wire.MRepoMoved: {From: []string{mesh.KindHub}, Serve: moved}}
}

// hubSource is gitcheckout.Source over the agent's link to its hub.
type hubSource struct{ m **mesh.Mesh }

// hub is a session with the hub the agent joined.
func (s hubSource) hub(ctx context.Context) (*tunnel.Peer, error) {
	name := (*s.m).Hub()
	if name == "" {
		return nil, errors.New("not joined to the hub yet")
	}
	return (*s.m).Session(ctx, name)
}

// Repos asks the hub for the repos this agent may fetch.
func (s hubSource) Repos(ctx context.Context) ([]wire.RepoHead, error) {
	p, err := s.hub(ctx)
	if err != nil {
		return nil, err
	}
	if err := wire.Need(p.Name, p.Version, wire.FeatRepos); err != nil {
		return nil, err
	}
	var out []wire.RepoHead
	return out, p.Call(ctx, wire.MRepos, struct{}{}, &out)
}

// Token asks the hub for a token that may read repo.
func (s hubSource) Token(ctx context.Context, repo string) (wire.RepoToken, error) {
	p, err := s.hub(ctx)
	if err != nil {
		return wire.RepoToken{}, err
	}
	if err := wire.Need(p.Name, p.Version, wire.FeatRepos); err != nil {
		return wire.RepoToken{}, err
	}
	var t wire.RepoToken
	return t, p.Call(ctx, wire.MRepoToken, wire.RepoTokenParams{Repo: repo}, &t)
}
