package pathsock

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// setDontFragment sets the don't-fragment bit on a socket's datagrams, so a
// QUIC packet too big for the path is dropped rather than split, and path MTU
// discovery sees the true size. PROBE ignores the kernel's cached path MTU:
// QUIC finds the size itself, per path.
func setDontFragment(rc syscall.RawConn) error {
	var e4, e6 error
	if err := rc.Control(func(fd uintptr) {
		e4 = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_MTU_DISCOVER, unix.IP_PMTUDISC_PROBE)
		e6 = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_MTU_DISCOVER, unix.IPV6_PMTUDISC_PROBE)
	}); err != nil {
		return err
	}
	if e4 != nil && e6 != nil {
		return errors.Join(e4, e6)
	}
	return nil
}

// tooBig reports whether a send failed because the datagram is larger than
// the path allows.
func tooBig(err error) bool { return errors.Is(err, unix.EMSGSIZE) }
