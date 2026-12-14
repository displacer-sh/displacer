//go:build !unix

package node

// fsSize is 0: the filesystem's size isn't read on this platform.
func fsSize(string) uint64 { return 0 }
