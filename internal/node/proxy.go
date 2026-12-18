package node

import (
	"context"
	"crypto/rand"
	"net"
	"slices"
	"sync"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// proxy is one service's listeners on this node, standing in for it while
// it runs on another node or in another instance.
type proxy struct {
	listeners []net.Listener
	ports     []int
	// secret is what the stand-in sends first. Anything else that reaches
	// a listener, such as another project's container or a host routing
	// to the bridge network, is refused.
	secret string

	mu sync.Mutex
	// target is the node where the service runs.
	target string
	// project is the instance to reach there.
	project string
	// held is set while the service moves and closed on release.
	held chan struct{}
}

// dest is where to send a connection, and, while the service moves, a
// channel closed when it is ready there.
func (px *proxy) dest() (target, project string, held <-chan struct{}) {
	px.mu.Lock()
	defer px.mu.Unlock()
	return px.target, px.project, px.held
}

// retarget points the proxy at a node; hold makes new connections wait
// until a later retarget without it (or the proxy closes).
func (px *proxy) retarget(target, project string, hold bool) {
	px.mu.Lock()
	defer px.mu.Unlock()
	px.target, px.project = target, project
	switch {
	case hold && px.held == nil:
		px.held = make(chan struct{})
	case !hold && px.held != nil:
		close(px.held)
		px.held = nil
	}
}

// maxHold bounds how long a held connection waits for a moving service.
const maxHold = 10 * time.Minute

// RunProxy stands in for a service that runs on p.Target: one listener per
// port on this host, and the engine's stand-in holding the service's name.
// A proxy that already exists with the same ports is retargeted in place:
// its container keeps running and new connections go to the new target.
func (r *Runtime) RunProxy(ctx context.Context, p wire.ProxySpec) error {
	tproj := p.TargetProject
	if tproj == "" {
		tproj = p.Project
	}
	key := p.Project + "/" + p.Service
	r.mu.Lock()
	px := r.proxies[key]
	r.mu.Unlock()
	if px != nil && slices.Equal(px.ports, p.Ports) {
		if c, err := r.Engine.Inspect(ctx, r.containerName(p.Project, p.Service, "proxy")); err == nil && c.Running() {
			px.retarget(p.Target, tproj, p.Hold)
			return nil
		}
	}
	if err := r.RemoveProxy(ctx, wire.Ref{Project: p.Project, Service: p.Service}); err != nil {
		return err
	}
	listenHost, _, err := r.ensureNetwork(ctx, p.Project)
	if err != nil {
		return err
	}
	px = &proxy{ports: slices.Clone(p.Ports), secret: rand.Text()}
	px.retarget(p.Target, tproj, p.Hold)
	targets := map[int]int{}
	for _, port := range p.Ports {
		ln, err := net.Listen("tcp", net.JoinHostPort(listenHost, "0"))
		if err != nil {
			px.close()
			return err
		}
		px.listeners = append(px.listeners, ln)
		targets[port] = ln.Addr().(*net.TCPAddr).Port
		go r.acceptLoop(ln, px, p.Project, p.Service, port)
	}
	r.mu.Lock()
	r.proxies[key] = px
	r.mu.Unlock()

	err = r.Engine.StandIn(ctx, engine.StandIn{
		Name: r.containerName(p.Project, p.Service, "proxy"), Scope: r.netName(p.Project),
		Alias: p.Service, Aliases: p.Aliases, Image: r.opts.ProxyImage, Labels: r.labels(p.Project, p.Service, "proxy"),
		Secret: px.secret, Targets: targets,
	})
	if err != nil {
		_ = r.RemoveProxy(ctx, wire.Ref{Project: p.Project, Service: p.Service})
		return err
	}
	return nil
}

// acceptLoop serves one proxy listener until it's closed. Each connection
// must start with the stand-in's line (readSource) before it's sent on and
// counted as traffic from its caller to service.
func (r *Runtime) acceptLoop(ln net.Listener, px *proxy, own, service string, port int) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = c.Close() }()
			source, err := r.readSource(c, own, px.secret)
			if err != nil {
				r.opts.Log.Warn("proxy connection refused", "service", service, "port", port, "err", err)
				return
			}
			up, err := r.proxyDial(px, service, port)
			if err != nil {
				r.opts.Log.Warn("proxy dial failed", "service", service, "port", port, "err", err)
				return
			}
			e := r.traffic.edge(own, source, service)
			e.conns.Add(1)
			e.active.Add(1)
			defer e.active.Add(-1)
			tunnel.Pipe(countConn{Conn: c, e: e}, up)
		}()
	}
}

// proxyDial connects a proxy's caller to where the service runs. While
// the service moves, the connection first waits for it to be ready there
// (or for the proxy to close, or maxHold), so callers see a pause. A target
// of this node means another instance here.
func (r *Runtime) proxyDial(px *proxy, service string, port int) (net.Conn, error) {
	if _, _, held := px.dest(); held != nil {
		t := time.NewTimer(maxHold)
		select {
		case <-held:
		case <-t.C:
		}
		t.Stop()
	}
	target, project, _ := px.dest()
	ctx, cancel := context.WithTimeout(context.Background(), wire.DialTimeout)
	defer cancel()
	if target == r.Name {
		return r.Dial(ctx, project, service, port)
	}
	return r.peerDial(ctx, target, project, service, port)
}

// close lets held connections go and closes the listeners, which ends
// their accept loops.
func (p *proxy) close() {
	p.mu.Lock()
	if p.held != nil {
		close(p.held)
		p.held = nil
	}
	p.mu.Unlock()
	for _, l := range p.listeners {
		_ = l.Close()
	}
}

// RemoveProxy closes a service's proxy listeners and removes its stand-in.
// A proxy that isn't there isn't an error.
func (r *Runtime) RemoveProxy(ctx context.Context, ref wire.Ref) error {
	key := ref.Project + "/" + ref.Service
	r.mu.Lock()
	if px := r.proxies[key]; px != nil {
		px.close()
		delete(r.proxies, key)
	}
	r.mu.Unlock()
	return r.Engine.Remove(ctx, r.containerName(ref.Project, ref.Service, "proxy"))
}
