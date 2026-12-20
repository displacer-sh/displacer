package pathsock

import (
	"errors"
	"syscall"
)

// DontFragment reports whether the Conn's sockets set the don't-fragment
// bit, so QUIC may run path MTU discovery over it. QUIC must then be told
// to start again (quic.Conn.ResetPathMTU) whenever OnPath reports a new
// path: the relay carries any size, and one direct path may carry less
// than another.
func (c *Conn) DontFragment() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, s := range c.main {
		if s == nil {
			continue
		}
		if !s.df {
			return false
		}
		n++
	}
	return n > 0
}

// SyscallConn lets quic-go see that datagrams carry the don't-fragment bit,
// which it needs before it runs path MTU discovery. The Conn sets the bit
// on its own sockets as it opens them (setDontFragment), so the RawConn
// does nothing.
func (c *Conn) SyscallConn() (syscall.RawConn, error) { return rawConn{}, nil }

// rawConn is a syscall.RawConn whose Control does nothing.
type rawConn struct{}

func (rawConn) Control(func(fd uintptr)) error { return nil }
func (rawConn) Read(func(fd uintptr) bool) error {
	return errors.ErrUnsupported
}
func (rawConn) Write(func(fd uintptr) bool) error {
	return errors.ErrUnsupported
}
