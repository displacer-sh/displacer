package cli

import (
	"net"
	"net/netip"
	"slices"
	"strings"
)

// maxReach caps how many addresses an agent reports, so a machine with
// many interfaces doesn't make laptops wait on each in turn.
const maxReach = 6

// reachAddrs is where an agent listening at listen may be dialed, best
// first (wire.MachineStats.Reach): the advertised hosts, with the listen
// port where they name none. Without those, the names laptops reached it
// by, then listen's own host, if it names one, else the addresses of
// addrs, this machine's interfaces. It is nil for an agent that listens
// nowhere.
//
// Interfaces' addresses leave out loopback, link-local and the bridges
// containers run on, which no laptop reaches, and put IPv4 first.
func reachAddrs(listen string, advertise, names []string, addrs []ifaceAddr) []string {
	if listen == "" || listen == "none" {
		return nil
	}
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return nil
	}
	var out []string
	add := func(a string) {
		if !slices.Contains(out, a) && len(out) < maxReach {
			out = append(out, a)
		}
	}
	if len(advertise) > 0 {
		for _, a := range advertise {
			if _, _, err := net.SplitHostPort(a); err != nil {
				a = net.JoinHostPort(strings.Trim(a, "[]"), port)
			}
			add(a)
		}
		return out
	}
	for _, n := range names {
		add(net.JoinHostPort(n, port))
	}
	if ip, err := netip.ParseAddr(host); host != "" && (err != nil || !ip.IsUnspecified()) {
		add(listen)
		return out
	}
	var v4, v6 []string
	for _, a := range addrs {
		if !reachable(a) {
			continue
		}
		if a.ip.Is4() {
			v4 = append(v4, net.JoinHostPort(a.ip.String(), port))
		} else {
			v6 = append(v6, net.JoinHostPort(a.ip.String(), port))
		}
	}
	for _, a := range append(v4, v6...) {
		add(a)
	}
	return out
}

// ifaceAddr is one address of a network interface.
type ifaceAddr struct {
	iface string
	ip    netip.Addr
}

// containerIfaces are the prefixes of the interfaces Docker, Kubernetes'
// network plugins and VMs make for containers.
var containerIfaces = []string{"docker", "br-", "veth", "cni", "flannel", "cali", "vxlan", "kube", "virbr", "lxc"}

// reachable says whether a laptop on some network might dial a.
func reachable(a ifaceAddr) bool {
	ip := a.ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range containerIfaces {
		if strings.HasPrefix(a.iface, p) {
			return false
		}
	}
	return true
}

// interfaceAddrs is the addresses of this machine's interfaces that are
// up; none if it can't list them.
func interfaceAddrs() []ifaceAddr {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []ifaceAddr
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range as {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				out = append(out, ifaceAddr{iface: i.Name, ip: p.Addr().Unmap()})
			}
		}
	}
	return out
}
