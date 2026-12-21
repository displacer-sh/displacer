package daemon

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
	"sync"

	"displacer.sh/displacer/internal/mesh"
)

// A machine's saved address can go stale: it got a new IP from DHCP, or
// moved from Wi-Fi to Ethernet. Each machine reports where it listens in
// its stats (wire.MachineStats.Reach), which reach this laptop over any
// link, the hub's relay included. The laptop dials those after the saved
// address (linkServer), and the mesh moves a relayed link back to direct
// once one answers with the machine's pinned certificate. An address only
// says where to dial, so a wrong one fails that check and changes nothing.
//
// When the address that worked isn't the saved one, and the saved one is
// an IP, the laptop saves the new one. A name, like studio.local, was
// chosen by whoever added the machine and survives new IPs, so it stays.

// reachBook is where each server last said it listens.
type reachBook struct {
	mu sync.Mutex
	by map[string][]string
}

// addrs is where to dial s: its saved address, then what it reported.
// None for a server reached through the hub.
func (b *reachBook) addrs(s server) []string {
	saved := s.Direct()
	if saved == "" {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []string{saved}
	for _, a := range b.by[s.Name] {
		if !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// set records what name reported and says whether it changed.
func (b *reachBook) set(name string, reach []string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if slices.Equal(b.by[name], reach) {
		return false
	}
	if b.by == nil {
		b.by = map[string][]string{}
	}
	b.by[name] = slices.Clone(reach)
	return true
}

// readdress takes a stats round's reports of where machines listen: it
// relinks a machine whose report changed, so its link tries the new
// addresses, and saves the address a direct link reached in place of a
// saved IP that no longer works.
func (d *Daemon) readdress(names []string, ms []machineSample) {
	if d.dev == nil {
		return
	}
	all, err := d.servers()
	if err != nil {
		return
	}
	for i, name := range names {
		s, ok := all[name]
		if !ok || s.Direct() == "" || ms[i].err != nil || ms[i].s.Reach == nil {
			continue
		}
		if d.reach.set(name, ms[i].s.Reach) {
			d.linkServer(s)
		}
	}
	for _, l := range d.mesh.Links() {
		s, ok := all[l.Name]
		if !ok || l.Kind != mesh.KindAgent {
			continue
		}
		if to := movedTo(s.Direct(), l); to != "" {
			if err := d.dev.SetMachineAddr(s.Name, to); err != nil {
				d.log.Warn("save a machine's new address", "machine", s.Name, "addr", to, "err", err)
				continue
			}
			d.note("%s is at %s now (it was at %s)", s.Name, to, s.Addr)
			s.Addr = to
			d.linkServer(s)
		}
	}
}

// movedTo is the address to save for a machine saved at saved, whose link
// is l: the address its direct link was dialed at, when that isn't saved
// and saved is an IP. Else "".
func movedTo(saved string, l mesh.LinkInfo) string {
	if saved == "" || l.Path != mesh.PathDirect || l.Dialed == "" || l.Dialed == saved {
		return ""
	}
	host, _, err := net.SplitHostPort(saved)
	if err != nil {
		return ""
	}
	if _, err := netip.ParseAddr(host); err != nil {
		return "" // a name: whoever added the machine chose it
	}
	return l.Dialed
}

// addrWhy warns about a machine whose direct link was dialed at an IP
// that isn't among the addresses it reports (reach): an agent in a VM
// behind its host's port forwarding, or behind its cloud's NAT, can't see
// the address it's reached at. If that IP changes, the laptop has nothing
// to find it again by. fix says how to give it one. A name it was dialed
// by needs no warning: the agent learns names from the handshake. Nothing
// is said for an agent too old to report its addresses.
func addrWhy(name string, l mesh.LinkInfo, reach []string) (why, fix string) {
	if l.Path != mesh.PathDirect || l.Dialed == "" || reach == nil || slices.Contains(reach, l.Dialed) {
		return "", ""
	}
	host, _, err := net.SplitHostPort(l.Dialed)
	if err != nil {
		return "", ""
	}
	if _, err := netip.ParseAddr(host); err != nil {
		return "", ""
	}
	why = fmt.Sprintf("it's reached at %s, an IP it doesn't report, so a new IP would lose it", l.Dialed)
	for _, a := range reach {
		if h, _, err := net.SplitHostPort(a); err == nil && net.ParseIP(h) == nil {
			return why, fmt.Sprintf("save it by the name it reports: `displacer machine addr %s %s`", name, a)
		}
	}
	fix = fmt.Sprintf("save it by a name that stays, such as its .local name: `displacer machine addr %s HOST`, "+
		"or set DISPLACER_AGENT_ADVERTISE in its agent.env to where it's reached and restart it", name)
	return why, fix
}
