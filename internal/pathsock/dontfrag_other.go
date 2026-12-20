//go:build !linux && !darwin

package pathsock

import (
	"errors"
	"syscall"
)

// setDontFragment isn't supported here, so QUIC keeps 1,280-byte packets.
func setDontFragment(syscall.RawConn) error { return errDontFragment }

var errDontFragment = errors.New("don't-fragment isn't supported on this platform")

func tooBig(error) bool { return false }
