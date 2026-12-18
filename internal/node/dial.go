package node

import (
	"context"
	"errors"
	"fmt"
	"net"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// Dial connects to a project's service as seen from this node: its real
// container here, or, if this node only has a proxy for it, the node that
// proxy points at. Overlays use this to reach base services without knowing
// where the base runs them.
func (r *Runtime) Dial(ctx context.Context, project, service string, port int) (net.Conn, error) {
	c, err := r.DialService(ctx, project, service, port)
	if err == nil {
		return c, nil
	}
	r.mu.Lock()
	px := r.proxies[project+"/"+service]
	r.mu.Unlock()
	if px == nil {
		return nil, err
	}
	target, _, _ := px.dest()
	if target == r.Name {
		return nil, err
	}
	return r.peerDial(ctx, target, project, service, port)
}

// DialService connects to a real service container on this node via its
// loopback-published port. Streams arriving over the tunnel use only this,
// so a forwarded connection is never forwarded again. A sleeping service is
// woken first, and the stream counts as use until it's closed.
func (r *Runtime) DialService(ctx context.Context, project, service string, port int) (net.Conn, error) {
	name, wakeProject, wakeService := r.resolve(project, service)
	if err := r.ensureAwake(ctx, wakeProject, wakeService, map[string]bool{}); err != nil {
		if errors.Is(err, engine.ErrNotFound) {
			return nil, fmt.Errorf("%s is not running on node %s", service, r.Name)
		}
		return nil, err
	}
	r.sleep.begin(name)
	c, err := r.dialPublished(ctx, name, service, port)
	if err != nil {
		r.sleep.end(name)
		return nil, err
	}
	return &trackedConn{Conn: c, done: func() { r.sleep.end(name) }}, nil
}

// resolve is the container project's service is here, and the project and
// service that name it for waking. The team's base, or the team's shared
// server, stands in for a member's own. A shared server sleeps like any
// service when no member uses it, and wakes for the first one.
func (r *Runtime) resolve(project, service string) (name, wakeProject, wakeService string) {
	if b, ok := r.boundBase(project, service); ok {
		return r.containerName(b.ID, service, "service"), b.ID, service
	}
	if srv, ok := r.bound(project, service); ok {
		return r.sharedContainer(srv.Key), teamProject(srv.Key), srv.Key.Service
	}
	return r.containerName(project, service, "service"), project, service
}

// dialPublished connects to a container's published port. For a service
// with replicas, name is its first container, and the stream goes to the
// replica ctx asks for (wire.WithReplica), else to the next ready one in
// turn, trying the others if it refuses.
func (r *Runtime) dialPublished(ctx context.Context, name, service string, port int) (net.Conn, error) {
	ci, err := r.Engine.Inspect(ctx, name)
	if err != nil {
		if errors.Is(err, engine.ErrNotFound) {
			return nil, fmt.Errorf("%s is not running on node %s", service, r.Name)
		}
		return nil, err
	}
	if replicasIn(ci.Labels) == 1 {
		return dialPort(ctx, ci, service, port)
	}
	cands, err := r.pickReplicas(ctx, name, ci.Labels, wire.ReplicaOf(ctx))
	if err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		return nil, fmt.Errorf("%s: none of its %d replicas is running on node %s", service, replicasIn(ci.Labels), r.Name)
	}
	var errs []error
	for _, c := range cands {
		conn, err := dialPort(ctx, c, service, port)
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	return nil, errs[0]
}

// dialPort connects to one container's published port.
func dialPort(ctx context.Context, ci engine.Workload, service string, port int) (net.Conn, error) {
	addr := ci.Ports[port]
	if addr == "" {
		return nil, fmt.Errorf("%s: port %d is not published", service, port)
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}
