package maplayout

import (
	"cmp"
	"fmt"
	"slices"
)

// kindRank orders hosts by kind: this Mac, servers, team servers, then
// anything else.
func kindRank(k HostKind) int {
	switch k {
	case KindThisMac:
		return 0
	case KindServer:
		return 1
	case KindTeam:
		return 2
	}
	return 3
}

// linkRank orders links best first: direct, p2p, relayed.
func linkRank(k LinkKind) int {
	switch k {
	case LinkDirect:
		return 0
	case LinkP2P:
		return 1
	}
	return 2
}

// normalize sorts every list into its fixed order and drops duplicates and
// dangling references, so nothing after it depends on input order.
func normalize(in Input) (Input, []string) {
	var problems []string
	hosts := slices.Clone(in.Hosts)
	slices.SortFunc(hosts, func(a, b Host) int {
		return cmp.Or(cmp.Compare(kindRank(a.Kind), kindRank(b.Kind)), cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.ID, b.ID), cmp.Compare(a.Kind, b.Kind), boolCmp(a.Online, b.Online))
	})
	seen := map[string]bool{}
	out := Input{Previous: in.Previous}
	for _, h := range hosts {
		if h.ID == "" || seen[h.ID] {
			problems = append(problems, fmt.Sprintf("host %q: empty or repeated id", h.ID))
			continue
		}
		seen[h.ID] = true
		out.Hosts = append(out.Hosts, h)
	}
	known := seen

	cs := slices.Clone(in.Containers)
	slices.SortFunc(cs, func(a, b Container) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Host, b.Host),
			cmp.Compare(a.Worktree, b.Worktree), cmp.Compare(a.Service, b.Service))
	})
	seenC := map[string]bool{}
	for _, c := range cs {
		switch {
		case c.ID == "" || seenC[c.ID]:
			problems = append(problems, fmt.Sprintf("container %q: empty or repeated id", c.ID))
		case !known[c.Host]:
			problems = append(problems, fmt.Sprintf("container %q: unknown host %q", c.ID, c.Host))
		default:
			seenC[c.ID] = true
			out.Containers = append(out.Containers, c)
		}
	}

	if in.Hub != nil {
		hub := *in.Hub
		if hub.On != "" && !known[hub.On] {
			problems = append(problems, fmt.Sprintf("hub: unknown host %q", hub.On))
			hub.On = ""
		}
		out.Hub = &hub
	}

	for _, l := range in.Links {
		if l.A > l.B {
			l.A, l.B = l.B, l.A
		}
		if !known[l.A] || !known[l.B] || l.A == l.B {
			problems = append(problems, fmt.Sprintf("link %s|%s: unknown or same host", l.A, l.B))
			continue
		}
		out.Links = append(out.Links, l)
	}
	slices.SortFunc(out.Links, func(a, b Link) int {
		return cmp.Or(cmp.Compare(a.A, b.A), cmp.Compare(a.B, b.B), cmp.Compare(linkRank(a.Kind), linkRank(b.Kind)),
			cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.LatencyMS, b.LatencyMS))
	})

	seenR := map[string]bool{}
	rs := slices.Clone(in.Routes)
	slices.SortFunc(rs, func(a, b Route) int { return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To)) })
	for _, r := range rs {
		id := routeID(r)
		switch {
		case seenR[id]:
		case !seenC[r.From] || !seenC[r.To] || r.From == r.To:
			problems = append(problems, fmt.Sprintf("route %s: unknown or same container", id))
		default:
			seenR[id] = true
			out.Routes = append(out.Routes, r)
		}
	}
	return out, problems
}

// boolCmp orders false before true.
func boolCmp(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}

// routeID names a route by its ends.
func routeID(r Route) string { return r.From + "->" + r.To }

// pairID names a pair of hosts the same whichever end comes first.
func pairID(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}
