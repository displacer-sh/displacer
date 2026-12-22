// displacer-source writes, lists and reads a synced source's copy for a
// displacer agent. It's in displacer's helper image, run in a container or
// pod that mounts the copy (internal/sourcefs says how).
package main

import (
	"os"

	"displacer.sh/displacer/internal/sourcefs"
)

func main() {
	h := sourcefs.Helper{MarkDir: "/tmp"}
	os.Exit(h.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
