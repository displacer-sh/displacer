package cli

import (
	"fmt"
	"os"

	"displacer.sh/displacer/internal/controller"
)

// warnHostNetwork says, for each host-networked service, where it will
// run and what that means (controller.HostNetworkNote).
func warnHostNetwork(p *placementPlan) {
	for _, svc := range p.proj.SortedNames() {
		if !p.proj.Services[svc].HostNetwork() {
			continue
		}
		pl := p.suggest[svc].Placement
		where := p.nodeOf(pl, "this machine")
		if where == "" {
			where = pl
		}
		fmt.Fprintln(os.Stderr, "warning: "+controller.HostNetworkNote(svc, where))
	}
}
