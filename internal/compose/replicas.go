package compose

import (
	"fmt"
	"strconv"
	"strings"
)

// A service with deploy.replicas (or scale) runs that many containers on
// its node, all answering to its name, as compose runs them. displacer
// keeps the one stable address: its stand-ins and host routes spread
// streams across the ready replicas, where compose leaves it to DNS. Each
// replica also answers to the name compose gives its container
// ("<project>-<service>-<n>").

// ReplicaAliases are the names compose gives the containers of a service
// with replicas in project, one per replica, which displacer keeps as
// each replica's own name in the network: nil for a service that runs one.
func (s *Service) ReplicaAliases(project string) []string {
	if s.Replicas <= 1 {
		return nil
	}
	out := make([]string, s.Replicas)
	for i := range out {
		out[i] = project + "-" + s.Name + "-" + strconv.Itoa(i+1)
	}
	return out
}

// hostPorts is a published port as host routes: one port, which reaches
// whichever replica is ready next, or a range ("8080-8082"), whose ports
// go to replicas 1, 2, 3 in turn as compose hands them out, as many as
// there are replicas. A range with one replica is its first port, which
// compose would take first. "0" publishes nothing, as compose picks a
// port for it that nothing relies on.
func hostPorts(published string, replicas int) ([]PortMapping, error) {
	lo, hi, isRange := strings.Cut(published, "-")
	first, err := strconv.Atoi(lo)
	if err != nil {
		return nil, err
	}
	if !isRange {
		if first == 0 {
			return nil, nil
		}
		return []PortMapping{{Host: first}}, nil
	}
	last, err := strconv.Atoi(hi)
	if err != nil {
		return nil, err
	}
	if first < 1 || last < first {
		return nil, fmt.Errorf("not a range of ports")
	}
	if replicas <= 1 {
		return []PortMapping{{Host: first}}, nil
	}
	n := min(last-first+1, replicas)
	out := make([]PortMapping, n)
	for i := range out {
		out[i] = PortMapping{Host: first + i, Replica: i + 1}
	}
	return out, nil
}

// applyReplicas runs one container of a job, which runs to its end once
// per start, of a service in another's network or the host's, whose
// replicas would all hold the same ports there, and of one with no
// network; each is warned about. A published range a job had for its
// replicas keeps its first port.
func applyReplicas(p *Project) {
	for _, name := range p.SortedNames() {
		s := p.Services[name]
		if s.Replicas <= 1 || !s.Follows() && s.NetworkMode == "" {
			continue
		}
		why := "a one-shot job runs once"
		switch {
		case s.NetworkOf != "":
			why = "it shares " + s.NetworkOf + "'s network, where replicas would hold the same ports"
		case s.NetworkMode == NetworkHost:
			why = "it runs with network_mode: host, where replicas would hold the same ports on its machine"
		case s.NetworkMode == NetworkNone:
			why = "it runs with network_mode: none, with no network for its replicas to share"
		}
		s.Warnings = append(s.Warnings, fmt.Sprintf("deploy.replicas: %d is not applied: %s, so it runs one container", s.Replicas, why))
		s.Replicas = 1
		kept := s.Published[:0]
		for _, pm := range s.Published {
			if pm.Replica <= 1 {
				pm.Replica = 0
				kept = append(kept, pm)
			}
		}
		s.Published = kept
	}
}
