package maplayout

import "slices"

// relayedOf names in's relayed links, "A|B" with A before B, in order.
// They pull the hub between the hosts they join (see newAffinity), so the
// places hosts and the hub took depend on them.
func relayedOf(in Input) []string {
	var out []string
	for _, l := range in.Links {
		if l.Kind != LinkRelayed {
			continue
		}
		a, b := l.A, l.B
		if a > b {
			a, b = b, a
		}
		out = append(out, a+"|"+b)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// relaid is prev as a Layout of in may keep it. When the links relayed
// through the hub aren't those prev was laid out with, the hub's place and
// the places of the hosts it stood between no longer follow from the
// links: the hosts and the hub are placed afresh, and containers keep
// their slots. A server whose relayed link turns p2p comes back beside
// this Mac instead of standing beyond the hub.
func relaid(prev *Placement, in Input) *Placement {
	if prev == nil || slices.Equal(prev.Relayed, relayedOf(in)) {
		return prev
	}
	return &Placement{Slots: prev.Slots}
}
