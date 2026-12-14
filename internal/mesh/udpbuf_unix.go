//go:build !windows

package mesh

import (
	"net"
	"syscall"
)

// readBuffer is c's receive buffer as the kernel reports it (Linux reports
// twice what it grants, for bookkeeping), or -1 if it can't tell.
func readBuffer(c *net.UDPConn) int {
	rc, err := c.SyscallConn()
	if err != nil {
		return -1
	}
	size := -1
	_ = rc.Control(func(fd uintptr) {
		if v, err := syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF); err == nil {
			size = v
		}
	})
	return size
}
