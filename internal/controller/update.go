package controller

import (
	"context"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Update asks the agent to update itself from its own release channel now
// (wire.MUpdate). It also returns the session it asked over: an agent
// that installs a build ends it when it restarts, which is how a caller
// tells the restart from the agent coming back. An agent without the
// feature is a wire.FeatureError, as from callFor.
func (r *RemoteNode) Update(ctx context.Context, p wire.UpdateParams) (wire.UpdateResult, *tunnel.Peer, error) {
	var out wire.UpdateResult
	pr, err := r.get()
	if err != nil {
		return out, nil, err
	}
	if err := r.need(pr, wire.FeatUpdateNow); err != nil {
		return out, nil, err
	}
	return out, pr, pr.Call(ctx, wire.MUpdate, p, &out)
}
