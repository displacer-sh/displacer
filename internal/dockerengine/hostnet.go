package dockerengine

import (
	"strconv"

	"github.com/moby/moby/api/types/container"
)

// hostPorts adds to ports, for a container in the host's network, each TCP
// port it exposes at the host's loopback: nothing is published, since it
// listens on the host's ports itself. The node reaches it there: an agent
// runs on Docker's host (a Linux server, or the Lima VM on macOS), and
// the laptop's Docker Desktop or OrbStack forwards what a host-networked
// container listens on in its VM to the Mac's loopback.
func hostPorts(ci container.InspectResponse, ports map[int]string) {
	if ci.HostConfig == nil || !ci.HostConfig.NetworkMode.IsHost() || ci.Config == nil {
		return
	}
	for p := range ci.Config.ExposedPorts {
		if p.Proto() == "tcp" {
			ports[int(p.Num())] = "127.0.0.1:" + strconv.Itoa(int(p.Num()))
		}
	}
}
