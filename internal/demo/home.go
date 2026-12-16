package demo

import (
	"context"
	"sort"
	"strings"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

// demoMemory is what the demo counts for each service coming home: the
// demo's services name no limits, and a plan with none shows little.
const demoMemory = 512 << 20

// HomePlan is what going offline would bring here, worked out from the
// world's statuses as the daemon does from its controllers.
func (d *Daemon) HomePlan(_ context.Context, id string) (daemon.HomePlan, error) {
	project, _, _ := strings.Cut(id, ".")
	var bases, overlays []string
	costs := map[string]controller.HomeCost{}
	for inst, st := range d.statuses {
		base, _, overlay := strings.Cut(inst, ".")
		if base != project {
			continue
		}
		if overlay {
			overlays = append(overlays, inst)
		} else {
			bases = append(bases, inst)
		}
		c := controller.HomeCost{Instance: inst}
		for _, s := range st.Services {
			if s.Placement == d.info.Node || (overlay && !s.Forked) {
				continue
			}
			c.Services = append(c.Services, s.Service)
			c.Memory += demoMemory
		}
		costs[inst] = c
	}
	if len(bases)+len(overlays) == 0 {
		return daemon.HomePlan{}, daemon.ErrNotFound
	}
	sort.Strings(bases)
	sort.Strings(overlays)
	return daemon.PlanHome(id, append(bases, overlays...), costs, nil), nil
}
