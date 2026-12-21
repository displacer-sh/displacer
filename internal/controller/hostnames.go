package controller

import (
	"context"
	"fmt"
	"net"
	"strconv"
)

// HTTPRoute is one hostname the host router serves for an instance.
type HTTPRoute struct {
	Host     string // "api.feat-login.demo.localhost", without a port
	Instance string // the instance ID
	Service  string
	Port     int  // the container port it serves
	Forked   bool // the instance runs the service itself (always, in a base)
}

// HTTPRoutes lists a hostname for every service with an HTTP port. In an
// overlay that includes unforked services: their hostname reaches the
// base's copy, so a worktree can use one set of URLs for everything.
func (c *Controller) HTTPRoutes() []HTTPRoute {
	var out []HTTPRoute
	for _, svc := range c.proj.SortedNames() {
		if p := c.httpPort(svc); p != 0 {
			out = append(out, HTTPRoute{Host: c.ident.Hostname(svc), Instance: c.id, Service: svc,
				Port: p, Forked: c.forked(svc)})
		}
	}
	return out
}

// httpPort is the container port svc serves HTTP on, as defined where it
// runs: in this instance if it runs svc, else in the base.
func (c *Controller) httpPort(svc string) int {
	if !c.forked(svc) {
		if s := c.base.proj.Services[svc]; s != nil {
			return s.HTTPPort
		}
		return 0
	}
	return c.proj.Services[svc].HTTPPort
}

// URL is svc's address through the host router; "" when it has no HTTP
// port or there is no router.
func (c *Controller) URL(svc string) string {
	if c.routerPort == 0 || c.httpPort(svc) == 0 {
		return ""
	}
	host := c.ident.Hostname(svc)
	if c.routerPort != 80 {
		host = net.JoinHostPort(host, strconv.Itoa(c.routerPort))
	}
	return "http://" + host
}

// DialService connects to a container port of svc wherever the instance's
// copy of it runs: its own for a forked service (every service of a base),
// the base's otherwise. The stream goes through the node the service runs
// on, like a host route, so it follows the service when it moves.
func (c *Controller) DialService(ctx context.Context, svc string, port int) (net.Conn, error) {
	if c.proj.Services[svc] == nil {
		return nil, fmt.Errorf("unknown service %q", svc)
	}
	if !c.forked(svc) {
		return c.base.DialService(ctx, svc, port)
	}
	done := c.gate(svc).Pass(ctx)
	conn, err := c.nodeFor(c.servingNode(svc)).Dial(ctx, c.id, svc, port)
	if err != nil {
		done()
		return nil, err
	}
	return &passedConn{Conn: conn, done: done}, nil
}

// Forked reports whether the instance runs svc itself: every service of a
// base, the forked ones of an overlay.
func (c *Controller) Forked(svc string) bool { return c.forked(svc) }
