package node

import (
	"fmt"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// LabelNetworkOf is, on a service's container that shares another's
// network (network_mode: service:X), the service X.
const LabelNetworkOf = "io.displacer.networkof"

// joinNetworkOf makes spec join the network of its service's X here: no
// scope, names or ports of its own. X must be the owner's own container
// here, not a team's shared server or base, whose network isn't theirs.
func (r *Runtime) joinNetworkOf(spec *engine.Spec, s wire.ServiceSpec) error {
	if _, ok := r.bound(s.Project, s.NetworkOf); ok {
		return fmt.Errorf("%s can't share %s's network: %s is the team's shared server here", s.Service, s.NetworkOf, s.NetworkOf)
	}
	if _, ok := r.boundBase(s.Project, s.NetworkOf); ok {
		return fmt.Errorf("%s can't share %s's network: %s is the team's base here", s.Service, s.NetworkOf, s.NetworkOf)
	}
	spec.NetworkOf = r.containerName(s.Project, s.NetworkOf, "service")
	spec.Scope, spec.Aliases, spec.Ports = "", nil, nil
	return nil
}
