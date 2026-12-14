package mesh

import "net"

// readBuffer can't tell on Windows; Windows doesn't cap SO_RCVBUF the way
// Linux does.
func readBuffer(*net.UDPConn) int { return -1 }
