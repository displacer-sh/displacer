package daemon

import (
	"context"
	"net"
	"sort"
	"strconv"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/router"
)

// serveRouter runs the host router until ctx is done. A router that can't
// listen (the port is taken) is reported, not fatal: everything else works
// without it.
func (d *Daemon) serveRouter(ctx context.Context) {
	addr := d.cfg.RouterAddr()
	if addr == "" {
		return
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		d.note("host router: can't listen on %s: %v (set DISPLACER_ROUTER_LISTEN)", addr, err)
		return
	}
	d.note("host router on http://%s (http://<service>.<project>.localhost:%d)", addr, d.routerPort())
	r := router.New(d.httpRoutes, d.log)
	d.goTracked(func() {
		if err := r.ServeListener(ctx, ln); err != nil {
			d.note("host router stopped: %v", err)
		}
	})
}

// routerPort is the router's port for URLs; 0 with no router.
func (d *Daemon) routerPort() int {
	_, p, err := net.SplitHostPort(d.cfg.RouterAddr())
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(p)
	return n
}

// httpRoutes is the router's table: every running instance's hostnames.
func (d *Daemon) httpRoutes() []router.Route {
	d.mu.Lock()
	ctls := make([]*controller.Controller, 0, len(d.projects))
	for _, p := range d.projects {
		if p.state == "up" && p.ctl != nil {
			ctls = append(ctls, p.ctl)
		}
	}
	d.mu.Unlock()
	sort.Slice(ctls, func(i, j int) bool { return ctls[i].ID() < ctls[j].ID() })
	var out []router.Route
	for _, c := range ctls {
		for _, hr := range c.HTTPRoutes() {
			out = append(out, router.Route{Host: hr.Host, Instance: hr.Instance, Service: hr.Service, Port: hr.Port,
				Dial: func(ctx context.Context) (net.Conn, error) { return c.DialService(ctx, hr.Service, hr.Port) }})
		}
	}
	return out
}
