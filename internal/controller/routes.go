package controller

import (
	"context"
	"fmt"
	"net"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// startRoutes binds each published port on this machine and forwards it to
// wherever the service currently runs. Run again after a reload, it keeps
// the routes that are still wanted, closes the rest and binds the new ones.
// On a reload it says where each new route is.
func (c *Controller) startRoutes() {
	defer func() {
		c.mu.Lock()
		c.routesStarted = true
		c.mu.Unlock()
	}()
	wanted := map[string]string{} // "svc:port" -> host address
	for _, svc := range c.proj.SortedNames() {
		for _, pm := range c.proj.Services[svc].Published {
			host := pm.HostIP
			if host == "" || host == "0.0.0.0" {
				host = "127.0.0.1" // never expose dev services on the LAN by default
			}
			wanted[routeKey(svc, pm)] = net.JoinHostPort(host, fmt.Sprint(pm.Host))
		}
	}
	c.mu.Lock()
	for key, ln := range c.routes {
		if ln.Addr().String() != wanted[key] {
			_ = ln.Close()
			delete(c.routes, key)
		}
	}
	c.mu.Unlock()
	for _, svc := range c.proj.SortedNames() {
		for _, pm := range c.proj.Services[svc].Published {
			key := routeKey(svc, pm)
			addr := wanted[key]
			c.mu.RLock()
			_, have := c.routes[key]
			c.mu.RUnlock()
			if have {
				continue
			}
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				c.problem("route %s -> %s:%d unavailable: %v (another process holds it: `lsof -nP -iTCP:%d -sTCP:LISTEN`)",
					addr, svc, pm.Container, err, pm.Host)
				continue
			}
			c.mu.Lock()
			c.routes[key] = ln
			again := c.routesStarted
			c.mu.Unlock()
			if again {
				c.event("%s:%d is reachable at %s", svc, pm.Container, addr)
			}
			go c.routeLoop(ln, svc, pm.Container, pm.Replica)
		}
	}
}

// routeKey is a host route's key in routes and hostPorts: "svc:port", and
// "svc:port#n" for replica n's own port of a published range.
func routeKey(svc string, pm compose.PortMapping) string {
	if pm.Replica > 0 {
		return fmt.Sprintf("%s:%d#%d", svc, pm.Container, pm.Replica)
	}
	return fmt.Sprintf("%s:%d", svc, pm.Container)
}

// routeLoop forwards each connection ln accepts to svc's port where it
// runs: to replica, if the route is one replica's own port, else to
// whichever replica is ready next.
func (c *Controller) routeLoop(ln net.Listener, svc string, port, replica int) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			done := c.gate(svc).Pass(context.Background())
			defer done()
			ctx, cancel := context.WithTimeout(wire.WithReplica(context.Background(), replica), wire.DialTimeout)
			up, err := c.nodeFor(c.servingNode(svc)).Dial(ctx, c.id, svc, port)
			cancel()
			if err != nil {
				c.log.Warn("route dial failed", "addr", ln.Addr().String(), "service", svc, "port", port, "err", err)
				_ = conn.Close()
				return
			}
			tunnel.Pipe(conn, up)
		}()
	}
}

// refreshRoutes gives each forked service with published ports a host port
// of its own (the base keeps the compose ports), and closes routes for
// services that are no longer forked. A port, once allocated, is reused
// while it's free. If something else has taken it, a new one is picked.
func (c *Controller) refreshRoutes() {
	wanted := map[string]bool{}
	for _, svc := range c.proj.SortedNames() {
		if !c.isForked(svc) {
			continue
		}
		for _, pm := range c.proj.Services[svc].Published {
			key := routeKey(svc, pm)
			wanted[key] = true
			c.mu.RLock()
			_, have := c.routes[key]
			hp := c.hostPorts[key]
			c.mu.RUnlock()
			if have {
				continue
			}
			ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", hp))
			if err != nil && hp != 0 {
				ln, err = net.Listen("tcp", "127.0.0.1:0")
			}
			if err != nil {
				c.problem("route for %s:%d unavailable: %v", svc, pm.Container, err)
				continue
			}
			c.mu.Lock()
			c.routes[key] = ln
			c.hostPorts[key] = ln.Addr().(*net.TCPAddr).Port
			c.mu.Unlock()
			c.event("%s:%d is reachable at %s", svc, pm.Container, ln.Addr())
			go c.routeLoop(ln, svc, pm.Container, pm.Replica)
		}
	}
	c.mu.Lock()
	for key, ln := range c.routes {
		if !wanted[key] {
			_ = ln.Close()
			delete(c.routes, key)
		}
	}
	c.mu.Unlock()
}

// servingNode is where a new connection to svc goes: the node it is placed
// on once it runs there, and until then (a move building, pulling or
// starting it on the new node) the node it still runs on. Dialing the
// placement alone would fail every new connection for as long as the
// build takes.
func (c *Controller) servingNode(svc string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	pl := c.placement[svc]
	if c.running[slot(pl, svc)] {
		return pl
	}
	for sl, on := range c.running {
		if n, s := splitSlot(sl); on && s == svc {
			return n
		}
	}
	return pl
}
