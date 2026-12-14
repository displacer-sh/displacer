package node

import (
	"context"
	"encoding/json"
	"fmt"

	"displacer.sh/displacer/internal/wire"
)

// teamRPC answers a person's team methods: the team's shared servers and
// bases on this machine.
func (r *Runtime) teamRPC(ctx context.Context, owner, method string, params json.RawMessage) (any, error) {
	if r.opts.Teams == nil || owner == "" {
		return nil, fmt.Errorf("%s: this node keeps no teams", method)
	}
	switch method {
	case wire.MTeamInfo:
		return wire.TeamInfo{Team: r.opts.Teams.TeamOf(owner)}, nil
	case wire.MUseShared:
		var p wire.SharedParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		return r.UseShared(ctx, owner, p)
	case wire.MTeamBase:
		var p wire.TeamBaseParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		return r.TeamBaseFor(ctx, owner, p)
	default:
		var p wire.SharedDatabaseParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		return r.SharedDatabase(ctx, owner, p)
	}
}
