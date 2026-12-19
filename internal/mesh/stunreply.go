package mesh

import (
	"net"

	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

// stunConn reads STUN requests and answers each from the address it
// arrived at. A hub listening on every address of a host with more than
// one (a cloud's reserved or floating IP beside the droplet's own) would
// otherwise answer from whichever address the route picks, and the node,
// which asked the other address, drops the answer. TCP gets this right by
// itself; UDP needs the destination of each packet (IP_PKTINFO).
type stunConn interface {
	read(b []byte) (n int, from net.Addr, dst net.IP, err error)
	write(b []byte, to net.Addr, src net.IP) error
}

// newSTUNConn wraps pc so answers leave from the address asked. Where the
// platform or the socket can't report destinations, it answers plainly.
func newSTUNConn(pc net.PacketConn) stunConn {
	uc, ok := pc.(*net.UDPConn)
	if !ok {
		return plainSTUN{pc}
	}
	la, _ := uc.LocalAddr().(*net.UDPAddr)
	if la != nil && la.IP.To4() != nil && !la.IP.Equal(net.IPv6zero) {
		p := ipv4.NewPacketConn(uc)
		if p.SetControlMessage(ipv4.FlagDst, true) == nil {
			return v4STUN{p}
		}
		return plainSTUN{pc}
	}
	p := ipv6.NewPacketConn(uc)
	if p.SetControlMessage(ipv6.FlagDst, true) == nil {
		return v6STUN{p, uc}
	}
	return plainSTUN{pc}
}

type plainSTUN struct{ pc net.PacketConn }

func (c plainSTUN) read(b []byte) (int, net.Addr, net.IP, error) {
	n, from, err := c.pc.ReadFrom(b)
	return n, from, nil, err
}

func (c plainSTUN) write(b []byte, to net.Addr, _ net.IP) error {
	_, err := c.pc.WriteTo(b, to)
	return err
}

type v4STUN struct{ p *ipv4.PacketConn }

func (c v4STUN) read(b []byte) (int, net.Addr, net.IP, error) {
	n, cm, from, err := c.p.ReadFrom(b)
	if cm == nil {
		return n, from, nil, err
	}
	return n, from, cm.Dst, err
}

func (c v4STUN) write(b []byte, to net.Addr, src net.IP) error {
	var cm *ipv4.ControlMessage
	if src != nil {
		cm = &ipv4.ControlMessage{Src: src}
	}
	_, err := c.p.WriteTo(b, cm, to)
	return err
}

// v6STUN also serves a dual-stack socket, where an IPv4 request's
// destination comes as an IPv4-mapped address. Its answer has to name the
// source with IPv4's packet info: the kernel sends to an IPv4-mapped
// address as IPv4 and ignores IPv6's.
type v6STUN struct {
	p  *ipv6.PacketConn
	uc *net.UDPConn
}

func (c v6STUN) read(b []byte) (int, net.Addr, net.IP, error) {
	n, cm, from, err := c.p.ReadFrom(b)
	if cm == nil {
		return n, from, nil, err
	}
	return n, from, cm.Dst, err
}

func (c v6STUN) write(b []byte, to net.Addr, src net.IP) error {
	if ua, ok := to.(*net.UDPAddr); ok && src.To4() != nil && ua.IP.To4() != nil {
		oob := (&ipv4.ControlMessage{Src: src.To4()}).Marshal()
		_, _, err := c.uc.WriteMsgUDP(b, oob, ua)
		return err
	}
	var cm *ipv6.ControlMessage
	if src != nil {
		cm = &ipv6.ControlMessage{Src: src}
	}
	_, err := c.p.WriteTo(b, cm, to)
	return err
}
