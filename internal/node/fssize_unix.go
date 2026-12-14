//go:build unix

package node

import "syscall"

// fsSize is the size of the filesystem holding path, or 0 if it can't be read.
func fsSize(path string) uint64 {
	var st syscall.Statfs_t
	if path == "" || syscall.Statfs(path, &st) != nil {
		return 0
	}
	return st.Blocks * uint64(st.Bsize) //nolint:gosec // Bsize is a small positive block size
}
