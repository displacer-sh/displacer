package compose

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// nonHTTPPorts are the default ports of common servers that don't speak
// HTTP. A service whose ports are all among them gets no hostname unless
// x-displacer.http_port names one.
var nonHTTPPorts = map[int]bool{
	5432: true, 3306: true, 1433: true, 1521: true, 27017: true, // databases
	6379: true, 11211: true, // caches
	5672: true, 9092: true, 4222: true, 1883: true, // brokers
	25: true, 587: true, 1025: true, 22: true, 53: true, // mail, ssh, dns
}

// httpPort picks the container port the host router serves for s: the
// x-displacer.http_port override (a port, or "none"), else the first
// published container port, else the first exposed one, skipping the
// well-known non-HTTP ports. 0 means the service has no hostname. s.Ports
// is sorted, so the exposed port chosen is the lowest.
func httpPort(s *Service, override any) (int, error) {
	switch v := override.(type) {
	case nil:
	case int:
		return checkHTTPPort(s, v)
	case string:
		if strings.EqualFold(v, "none") || v == "" {
			return 0, nil
		}
		p, err := strconv.Atoi(v)
		if err != nil {
			return 0, fmt.Errorf("x-displacer.http_port: want a container port or none, got %q", v)
		}
		return checkHTTPPort(s, p)
	case bool:
		if !v {
			return 0, nil
		}
		return 0, fmt.Errorf("x-displacer.http_port: want a container port or none, got true")
	default:
		return 0, fmt.Errorf("x-displacer.http_port: want a container port or none, got %v", v)
	}
	for _, pm := range s.Published {
		if !nonHTTPPorts[pm.Container] {
			return pm.Container, nil
		}
	}
	for _, p := range s.Ports {
		if !nonHTTPPorts[p] {
			return p, nil
		}
	}
	return 0, nil
}

// checkHTTPPort validates an http_port override. A port the image listens
// on without declaring it is added to s.Ports, so the service still
// exposes it.
func checkHTTPPort(s *Service, p int) (int, error) {
	if p == 0 {
		return 0, nil
	}
	if p < 0 || p > 65535 {
		return 0, fmt.Errorf("x-displacer.http_port: %d is not a port", p)
	}
	if !slices.Contains(s.Ports, p) {
		s.Ports = append(s.Ports, p)
		slices.Sort(s.Ports)
	}
	return p, nil
}
