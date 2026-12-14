// Command displacer runs services from a compose project on this machine or
// on shared container servers, with stable addresses. All of the work is in
// internal/cli.
package main

import (
	"os"

	"displacer.sh/displacer/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
