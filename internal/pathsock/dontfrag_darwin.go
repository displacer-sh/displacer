package pathsock

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// setDontFragment sets the don't-fragment bit on a socket's datagrams, so a
// QUIC packet too big for the path is dropped rather than split, and path MTU
// discovery sees the true size.
func setDontFragment(rc syscall.RawConn) error {
	var cerr error
	if err := rc.Control(func(fd uintptr) {
		sa, err := unix.Getsockname(int(fd))
		if err != nil {
			cerr = err
			return
		}
		switch sa.(type) {
		case *unix.SockaddrInet4:
			cerr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_DONTFRAG, 1)
		case *unix.SockaddrInet6:
			cerr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_DONTFRAG, 1)
		}
	}); err != nil {
		return err
	}
	return cerr
}

// tooBig reports whether a send failed because the datagram is larger than
// the path allows.
func tooBig(err error) bool { return errors.Is(err, unix.EMSGSIZE) }
