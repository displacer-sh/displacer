package compose

import (
	"slices"
	"strconv"
	"strings"
)

// A service with network_mode: host runs in its machine's own network, as
// under compose: it listens on the machine's interfaces and sees its LAN.
// It has no address on the project's network, so displacer gives it its
// name there with a stand-in on every node, the one beside it included,
// which reaches it on the machine's own ports. It runs where it's first
// placed: nothing moves it but shift, and it never sleeps, since nothing
// that wakes a service sees what reaches it from outside the project.
//
// A service with network_mode: none has no network at all: no name, no
// ports and nothing to stand in for. Nothing ties it to a machine, so it
// moves like any other.

// network_mode values a service runs with outside the project's network.
const (
	NetworkHost = "host"
	NetworkNone = "none"
)

// HostNetwork reports whether s runs with network_mode: host.
func (s *Service) HostNetwork() bool { return s.NetworkMode == NetworkHost }

// applyNetworkMode sets NetworkMode from compose's network_mode and drops
// what doesn't apply with it. Under host, ports: are only the ports it
// listens on, published by nothing (Docker ignores them too), so the
// laptop makes no host route for them. Under none it has no ports.
func applyNetworkMode(s *Service, mode string, warn func(string, ...any)) {
	switch mode {
	case NetworkHost:
		if len(s.Published) > 0 {
			warn("ports aren't published with network_mode: host. It listens on its machine's own ports, and the project reaches it by name on %s", portList(s.Ports))
		}
		s.Published = nil
	case NetworkNone:
		if len(s.Ports) > 0 {
			warn("ports and expose don't apply with network_mode: none: it has no network")
		}
		s.Ports, s.Published, s.HTTPPort, s.Aliases = nil, nil, 0, nil
	default:
		return
	}
	s.NetworkMode = mode
	s.Sleep = SleepNever
}

// portList is ports as "80, 443".
func portList(ports []int) string {
	out := make([]string, len(ports))
	for i, p := range slices.Sorted(slices.Values(ports)) {
		out[i] = strconv.Itoa(p)
	}
	return strings.Join(out, ", ")
}
