package daemon

import (
	"fmt"
	"net"
	"strings"

	"displacer.sh/displacer/internal/mesh"
)

// Why a team machine is unreachable, in words, and what to run about it.
// The mesh keeps how each way of reaching the node failed (an address, the
// hub); this reads those failures as a person would. `ls`, the app and
// the menu bar show it, so a server that can't be reached says why instead
// of only "disconnected".

// explain says why server a's link l is down and what fixes it; both are
// "" while it is connected. hubJoined is whether this machine joined a hub.
func explain(a server, l mesh.LinkInfo, hubJoined bool) (why, fix string) {
	if l.Connected {
		return "", ""
	}
	var reasons []string
	direct, viaHub := "", ""
	for _, at := range l.Attempts {
		if at.Via != "" {
			viaHub = relayReason(a.Name, at)
			reasons = append(reasons, viaHub)
			continue
		}
		direct = directReason(at)
		reasons = append(reasons, direct)
	}
	if len(l.Attempts) == 0 {
		return "not reached yet", ""
	}
	notOnHub := strings.Contains(viaHub, "isn't on the hub")
	switch {
	case !hubJoined && a.Direct() != "":
		reasons = append(reasons, "and this machine hasn't joined a hub to reach it any other way")
		fix = "join a hub (`displacer hub join HOST:PORT TOKEN`) and put " + a.Name + " on it; `displacer doctor " + a.Name + "` checks each step"
	case notOnHub && a.Direct() != "":
		fix = "put " + a.Name + " on the hub: in its agent.env set DISPLACER_HUB and DISPLACER_HUB_TOKEN, then restart the agent (on its LAN, or over SSH); `displacer doctor " + a.Name + "` checks each step"
	case notOnHub:
		fix = "start " + a.Name + "'s agent, or check it joins the hub (its log says why it can't); `displacer doctor " + a.Name + "`"
	case strings.Contains(direct+viaHub, "another certificate"):
		fix = "if " + a.Name + " was rebuilt, add it to the team again: `displacer machine rm " + a.Name + "`, then `displacer machine add`"
	default:
		fix = "`displacer doctor " + a.Name + "` checks each step"
	}
	return strings.Join(reasons, "; "), fix
}

// directReason reads a failed direct connection.
func directReason(at mesh.Attempt) string {
	host := at.Addr
	if h, _, err := net.SplitHostPort(at.Addr); err == nil {
		host = h
	}
	e := at.Err
	switch {
	case strings.Contains(e, "no such host") || strings.Contains(e, "lookup "):
		if strings.HasSuffix(host, ".local") {
			return fmt.Sprintf("%s doesn't resolve here (an mDNS name: only on its own LAN)", host)
		}
		return fmt.Sprintf("%s doesn't resolve here", host)
	case strings.Contains(e, "connection refused"):
		return fmt.Sprintf("nothing listens at %s (the agent is stopped, or that address is another machine now)", at.Addr)
	case strings.Contains(e, "i/o timeout") || strings.Contains(e, "deadline exceeded") ||
		strings.Contains(e, "no route to host") || strings.Contains(e, "network is unreachable") ||
		strings.Contains(e, "host is down"):
		return fmt.Sprintf("%s doesn't answer (not on this network, or a firewall)", at.Addr)
	case strings.Contains(e, "certificate changed"):
		return fmt.Sprintf("%s presents another certificate than the one pinned (rebuilt, or another machine)", at.Addr)
	case strings.Contains(e, "unauthorized") || strings.Contains(e, "prove it holds the token"):
		return fmt.Sprintf("%s refused this machine's token", at.Addr)
	}
	return at.Addr + ": " + e
}

// relayReason reads a failed try through a relay (the hub). The hub
// answers "is not connected" for a node that never joined it, or left.
func relayReason(name string, at mesh.Attempt) string {
	e := at.Err
	switch {
	case strings.Contains(e, "node "+at.Via+" is not connected"):
		return "this machine isn't connected to the hub " + at.Via
	case strings.Contains(e, "is not connected"):
		return name + " isn't on the hub"
	case strings.Contains(e, "unauthorized") || strings.Contains(e, "prove it holds the token"):
		return name + " (through the hub) refused this machine's token"
	case strings.Contains(e, "certificate changed"):
		return name + " (through the hub) presents another certificate than the one pinned"
	}
	return "through the hub: " + e
}
