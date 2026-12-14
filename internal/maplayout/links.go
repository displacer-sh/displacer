package maplayout

import (
	"fmt"
	"slices"
)

// effectiveLinks keeps one link per pair of hosts: the best kind (direct,
// then p2p, then relayed). A relayed link beside a direct or p2p one is
// dropped: it would only repeat the pair through the hub.
func effectiveLinks(ls []Link) (keep []Link, dropped, problems []string) {
	byPair := map[string]bool{}
	for _, l := range ls { // sorted: pair, then best kind first
		id := pairID(l.A, l.B)
		switch {
		case !byPair[id]:
			byPair[id] = true
			keep = append(keep, l)
		case l.Kind == LinkRelayed:
			dropped = append(dropped, id)
		default:
			problems = append(problems, fmt.Sprintf("link %s: more than one %s link", id, l.Kind))
		}
	}
	return keep, slices.Compact(dropped), problems
}

func clamp(v, lo, hi float64) float64 { return max(lo, min(hi, v)) }
