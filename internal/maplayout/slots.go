package maplayout

// assignSlots gives every container a slot index on its host. Index i is
// the i-th position of the host's spiral (centre, then ring after ring,
// each from the top, clockwise). A container keeps its Previous index on
// the same host when that index is free (in ID order, the first claim
// wins); the rest take the lowest free indices in ID order. So adding a
// container never moves another, and a removed one leaves a hole the next
// arrival fills.
func assignSlots(cs []Container, prev *Placement) map[string]int {
	byHost := map[string][]Container{}
	var order []string
	for _, c := range cs { // cs is in ID order
		if _, ok := byHost[c.Host]; !ok {
			order = append(order, c.Host)
		}
		byHost[c.Host] = append(byHost[c.Host], c)
	}
	out := make(map[string]int, len(cs))
	for _, h := range order {
		taken := map[int]bool{}
		var rest []Container
		for _, c := range byHost[h] {
			if prev != nil {
				if ref, ok := prev.Slots[c.ID]; ok && ref.Host == h && ref.Index >= 0 && !taken[ref.Index] {
					taken[ref.Index] = true
					out[c.ID] = ref.Index
					continue
				}
			}
			rest = append(rest, c)
		}
		next := 0
		for _, c := range rest {
			for taken[next] {
				next++
			}
			taken[next] = true
			out[c.ID] = next
		}
	}
	return out
}

// hostRings is the ring count a host needs for its highest slot index,
// and never fewer than it had in prev: a container leaving the outer ring
// leaves a hole rather than shrinking the territory under the others.
func hostRings(cs []Container, slot map[string]int, host string, prev *Placement) int {
	top := 0
	for _, c := range cs {
		if c.Host == host && slot[c.ID] > top {
			top = slot[c.ID]
		}
	}
	n := ringsFor(top + 1)
	if prev != nil {
		n = max(n, prev.Hosts[host].Rings)
	}
	return n
}
