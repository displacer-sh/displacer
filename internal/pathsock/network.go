package pathsock

import (
	"net"
	"net/netip"
	"strings"
)

// Network is where a Conn opens its UDP sockets and finds its addresses.
// [System] is the real one. Tests use a simulated one with NATs in it.
type Network interface {
	// ListenUDP opens a UDP socket. network is "udp4" or "udp6".
	ListenUDP(network string, laddr netip.AddrPort) (PacketConn, error)
	// Addrs lists this host's interface addresses.
	Addrs() ([]netip.Addr, error)
}

// PacketConn is the part of *net.UDPConn a Conn uses.
type PacketConn interface {
	ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error)
	WriteToUDPAddrPort(b []byte, addr netip.AddrPort) (int, error)
	LocalAddr() net.Addr
	Close() error
}

// System is the host's own network. Sized, if set, is called with each
// socket it opens, to set its buffers.
type System struct {
	Sized func(*net.UDPConn)
}

// ListenUDP opens a real UDP socket.
func (s System) ListenUDP(network string, laddr netip.AddrPort) (PacketConn, error) {
	c, err := net.ListenUDP(network, net.UDPAddrFromAddrPort(laddr))
	if err != nil {
		return nil, err
	}
	if s.Sized != nil {
		s.Sized(c)
	}
	return c, nil
}

// Addrs lists the addresses of every interface that is up, but for
// containers' (containerIface).
func (System) Addrs() ([]netip.Addr, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || containerIface(ifc.Name) {
			continue
		}
		as, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range as {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				out = append(out, p.Addr().Unmap())
			}
		}
	}
	return out, nil
}

// containerIface reports whether an interface is one a container engine
// or a cluster made: Docker's bridges and veths, CNI's and the like. They
// come and go with every project and are no way in from another host.
func containerIface(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "cni", "flannel", "cali", "cilium", "vxlan", "kube", "virbr", "lxc", "podman"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// usable reports whether a is worth offering to the other end: not
// unspecified, multicast or link-local, and loopback only in tests.
func usable(a netip.Addr, loopback bool) bool {
	switch {
	case !a.IsValid(), a.IsUnspecified(), a.IsMulticast(), a.IsLinkLocalUnicast():
		return false
	case a.IsLoopback():
		return loopback
	}
	return true
}

// portOf is the port a PacketConn is bound to.
func portOf(pc PacketConn) uint16 {
	if ua, ok := pc.LocalAddr().(*net.UDPAddr); ok {
		return uint16(ua.Port)
	}
	if ap, err := netip.ParseAddrPort(pc.LocalAddr().String()); err == nil {
		return ap.Port()
	}
	return 0
}
