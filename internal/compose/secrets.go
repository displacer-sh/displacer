package compose

import (
	"fmt"
	"path"

	"github.com/compose-spec/compose-go/v2/types"
)

// secretMounts turns a service's file secrets into read-only bind mounts
// where compose puts them: /run/secrets/NAME, or the target the service
// names. Like any bind mount, they keep the service on this machine.
// Secrets from the environment or written inline aren't run yet.
func secretMounts(sc types.ServiceConfig, defs types.Secrets, warn func(string, ...any)) ([]Volume, error) {
	var vs []Volume
	for _, ref := range sc.Secrets {
		def, ok := defs[ref.Source]
		switch {
		case !ok:
			return nil, fmt.Errorf("secrets: %s isn't in the top-level secrets", ref.Source)
		case bool(def.External):
			return nil, fmt.Errorf("secrets: %s is external, which only a swarm provides", ref.Source)
		case def.File == "":
			return nil, fmt.Errorf("secrets: %s comes from the environment or inline content, which displacer doesn't run yet; use a file secret", ref.Source)
		}
		target := ref.Target
		if target == "" {
			target = ref.Source
		}
		if !path.IsAbs(target) {
			target = "/run/secrets/" + target
		}
		if ref.UID != "" || ref.GID != "" || ref.Mode != nil {
			warn("secrets %s: uid, gid and mode aren't applied; the file keeps its own", ref.Source)
		}
		vs = append(vs, Volume{Source: def.File, Target: target, Bind: true, RO: true})
	}
	return vs, nil
}
