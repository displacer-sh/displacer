package compose

import (
	"fmt"
	"slices"
	"strings"
)

// A service with network_mode: service:X shares X's network namespace:
// it has no address or ports of its own, reaches X on 127.0.0.1, and X's
// ports serve its listeners. So it runs on X's node, beside X's container,
// and moves with X. NetworkOf is X.

// networkOf is the service a network_mode names, "" for the project's own
// network or for host and none (hostnet.go). container: names a container
// outside the project, which may be on any machine, and is refused.
func networkOf(mode string) (string, error) {
	switch {
	case mode == "" || mode == "bridge" || mode == "default" || mode == NetworkHost || mode == NetworkNone:
		return "", nil
	case strings.HasPrefix(mode, "service:"):
		return strings.TrimPrefix(mode, "service:"), nil
	}
	return "", fmt.Errorf("network_mode %s: displacer runs each service on its project's own network, so it can be reached at its name wherever it runs; service:NAME, host and none are the other modes it supports", mode)
}

// checkNetworkOf refuses a network_mode: service:X that displacer can't
// run, and makes the service depend on X, so X starts first.
func checkNetworkOf(p *Project) error {
	for _, name := range p.SortedNames() {
		s := p.Services[name]
		if s.NetworkOf == "" {
			continue
		}
		x := p.Services[s.NetworkOf]
		switch {
		case x == nil:
			return fmt.Errorf("service %s: network_mode names unknown service %q", name, s.NetworkOf)
		case x.Name == name:
			return fmt.Errorf("service %s: network_mode can't name the service itself", name)
		case x.NetworkMode != "":
			return fmt.Errorf("service %s: network_mode names %s, which runs with network_mode %s; give %s network_mode %s too", name, x.Name, x.NetworkMode, name, x.NetworkMode)
		case x.NetworkOf != "":
			return fmt.Errorf("service %s: network_mode names %s, which shares %s's network itself; name %s", name, x.Name, x.NetworkOf, x.NetworkOf)
		case len(s.Ports) > 0:
			return fmt.Errorf("service %s: it shares %s's network, so it has no ports of its own; publish or expose them on %s", name, x.Name, x.Name)
		case s.Run != nil && (s.Run.Hostname != "" || len(s.Run.ExtraHosts) > 0):
			return fmt.Errorf("service %s: it shares %s's network, so hostname and extra_hosts belong on %s", name, x.Name, x.Name)
		case hasNamedVolume(s):
			return fmt.Errorf("service %s: it shares %s's network and moves with it, so its named volumes can't come along yet; mount them on %s", name, x.Name, x.Name)
		case s.IsJob() || x.IsJob():
			return fmt.Errorf("service %s: a one-shot job can't share a network or have its network shared", name)
		}
		if !slices.Contains(s.DependsOn, x.Name) {
			s.DependsOn = append(s.DependsOn, x.Name)
			slices.Sort(s.DependsOn)
		}
	}
	return nil
}

// Follows reports whether s has no placement of its own: a job, or a
// service that shares another's network. Leader says whose it takes.
func (s *Service) Follows() bool { return s.IsJob() || s.NetworkOf != "" }

// Leader is the service name runs beside: a job's parent, or the service
// whose network it shares, followed until one that places itself. It's
// name itself for a service that isn't a follower. It follows at most as
// many links as there are services, so a cycle can't loop forever.
func (p *Project) Leader(name string) string {
	for range len(p.Services) {
		s := p.Services[name]
		switch {
		case s == nil:
			return name
		case s.NetworkOf != "":
			name = s.NetworkOf
		case s.IsJob():
			name = s.JobFor[0]
		default:
			return name
		}
	}
	return name
}

// NetworkSharers is the services that share name's network, sorted.
func (p *Project) NetworkSharers(name string) []string {
	var out []string
	for _, n := range p.SortedNames() {
		if p.Services[n].NetworkOf == name {
			out = append(out, n)
		}
	}
	return out
}

// hasNamedVolume reports whether s mounts a named volume.
func hasNamedVolume(s *Service) bool {
	return slices.ContainsFunc(s.Volumes, func(v Volume) bool { return !v.Bind })
}
