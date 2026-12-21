package daemon

import (
	"net"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/wire"
)

// AgentInfo is one server (a team machine) or the hub, and its link.
type AgentInfo struct {
	Name string `json:"name"`
	// Host names its host for its vendor mark ("hetzner", "aws", …), from
	// its tags; "" when nothing says.
	Host      string `json:"host,omitempty"`
	Addr      string `json:"addr"`
	Connected bool   `json:"connected"`
	// Connecting: not up yet, but only just added (the daemon started or
	// it was just added); no Why until that passes.
	Connecting bool   `json:"connecting,omitempty"`
	Path       string `json:"path,omitempty"`
	Via        string `json:"via,omitempty"`
	// On, for the hub: the machine it runs on, when a link here reached
	// that machine at the hub's own host.
	On string `json:"on,omitempty"`
	// Remote is the host a direct or hole-punched link reached it at.
	Remote string `json:"remote,omitempty"`
	// NAT is the kind of NAT the machine found itself behind (wire.NATOpen
	// and so on), for a link over the path layer. ManyPorts says many-ports
	// punching found its direct path.
	NAT       string `json:"nat,omitempty"`
	ManyPorts bool   `json:"manyPorts,omitempty"`
	// RelayWhy and RelayFix say, for a link that is relayed, why it isn't
	// direct and what would let it be.
	RelayWhy string `json:"relayWhy,omitempty"`
	RelayFix string `json:"relayFix,omitempty"`
	// AddrWhy and AddrFix warn, for a machine linked directly, that the
	// address it's reached at isn't one it reports, so it can't be found
	// again after its IP changes, and say what to do (addrWhy).
	AddrWhy string `json:"addrWhy,omitempty"`
	AddrFix string `json:"addrFix,omitempty"`
	// Fingerprint is its certificate: the machine record's, or the hub's
	// pinned when it was joined.
	Fingerprint string `json:"fingerprint,omitempty"`
	// While it is down: since when, whether it was ever up, why in words,
	// what fixes it, and each way of reaching it that failed.
	DownSince time.Time      `json:"downSince,omitzero"`
	WasUp     bool           `json:"wasUp,omitempty"`
	Why       string         `json:"why,omitempty"`
	Fix       string         `json:"fix,omitempty"`
	Attempts  []mesh.Attempt `json:"attempts,omitempty"`
	// The machine's build as it said in the handshake: its
	// release, protocol level and features, legacy for a build from before
	// versions, and a note on how it fits with this machine's build. Left
	// out until it has connected once.
	Build    string       `json:"build,omitempty"`
	Proto    int          `json:"proto,omitempty"`
	Features []string     `json:"features,omitempty"`
	Legacy   bool         `json:"legacy,omitempty"`
	Compat   *wire.Compat `json:"compat,omitempty"`
	// Release is what the machine's release channel offered at its last
	// check, from its stats (the hub's from its hubRelease): offered is the
	// newest release, and newer says it would take it (an update is
	// available). Left out when it has no channel, hasn't checked yet, or
	// predates feature updateNow (hubUpdate for the hub).
	Release *wire.ReleaseStatus `json:"release,omitempty"`
	// Platform is what the machine runs on, from its stats: its engine and
	// the cloud it's in. Left out until it has answered one, and by a
	// build from before platforms.
	Platform *wire.Platform `json:"platform,omitempty"`
}

// hubOn is the machine the hub at addr runs on: the one whose address, or
// the host a direct or hole-punched link reached it at, is the hub's host.
// Addresses are compared as written, so a hub joined by a name matches a
// machine added by that name; nothing is looked up.
func hubOn(addr string, agents map[string]server, links map[string]mesh.LinkInfo) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return ""
	}
	for _, a := range agents {
		if h, _, err := net.SplitHostPort(a.Addr); err == nil && h == host {
			return a.Name
		}
		if links[a.Name].Remote == host {
			return a.Name
		}
	}
	return ""
}

// agentInfo is every team machine and the joined hub, with its link, why
// it is down and its build.
func (d *Daemon) agentInfo() []AgentInfo {
	agents, _ := d.servers()
	links := map[string]mesh.LinkInfo{}
	for _, l := range d.mesh.Links() {
		links[l.Name] = l
	}
	h, hubJoined, _ := d.pairs.Hub()
	out := []AgentInfo{}
	for _, a := range agents {
		l := links[a.Name]
		why, fix := "", ""
		if !l.Connecting {
			why, fix = explain(a, l, hubJoined)
		}
		ai := AgentInfo{Name: a.Name, Addr: a.Addr, Connected: l.Connected, Connecting: l.Connecting,
			Path: string(l.Path), Via: l.Via, Remote: l.Remote,
			Fingerprint: a.Fingerprint, DownSince: l.DownSince, WasUp: l.WasUp, Why: why, Fix: fix, Attempts: l.Attempts}
		ai.NAT, ai.ManyPorts = l.NAT, l.ManyPorts
		ai.RelayWhy, ai.RelayFix = relayWhy(a.Name, l, time.Now())
		if st, ok := d.lastStats(a.Name); ok {
			ai.AddrWhy, ai.AddrFix = addrWhy(a.Name, l, st.Reach)
		}
		d.versionInfo(&ai, a.Name, l)
		ai.Release = d.releaseOf(a.Name)
		ai.Platform = d.platformOf(a.Name)
		out = append(out, ai)
	}
	if hubJoined {
		l := links[h.Name]
		why := ""
		if !l.Connected && !l.Connecting && len(l.Attempts) > 0 {
			why = directReason(l.Attempts[0])
		}
		ai := AgentInfo{Name: h.Name + " (hub)", Addr: h.Addr, Connected: l.Connected, Connecting: l.Connecting,
			Path: string(l.Path), On: hubOn(h.Addr, agents, links),
			Fingerprint: h.Fingerprint, DownSince: l.DownSince, WasUp: l.WasUp, Why: why, Attempts: l.Attempts}
		d.versionInfo(&ai, h.Name, l)
		ai.Release = d.hubRel.get()
		out = append(out, ai)
	}
	return out
}
