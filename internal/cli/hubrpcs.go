package cli

import (
	"context"
	"encoding/json"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// hubRPCs are the hub's RPCs beyond the mesh's own: the build's
// (Extension.Hub), else NoRepos. stop ends what they started.
func hubRPCs(ctx context.Context, e *env, stateDir string, peer func(string) (*tunnel.Peer, error)) (
	map[string]mesh.RPC, func(), error) {
	if e.ext.Hub != nil {
		return e.ext.Hub(ctx, &Host{e: e}, stateDir, peer)
	}
	return NoRepos(), func() {}, nil
}

// NoRepos is the RPCs of a hub with no repos to offer. It answers
// wire.MRepos from members with an empty list, so agents' checkouts find
// nothing to fetch. The open core's hub serves it, and a build's
// [Extension.Hub] may too.
func NoRepos() map[string]mesh.RPC {
	none := func(context.Context, *tunnel.Peer, json.RawMessage) (any, error) { return []wire.RepoHead{}, nil }
	return map[string]mesh.RPC{wire.MRepos: {From: []string{mesh.KindMember}, Serve: none}}
}
