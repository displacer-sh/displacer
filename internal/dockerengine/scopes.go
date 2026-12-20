package dockerengine

import (
	"context"
	"fmt"

	"displacer.sh/displacer/internal/engine"
)

// EnsureScope creates the bridge network if it's missing. Docker Desktop
// and OrbStack forward host.docker.internal to the host's loopback, so the
// node listens there. Elsewhere it listens on the bridge's gateway.
func (e *Engine) EnsureScope(ctx context.Context, name string, labels map[string]string) (engine.Scope, error) {
	n, err := e.D.EnsureNetwork(ctx, name, labels)
	if err != nil {
		return engine.Scope{}, err
	}
	if hostLoopback() {
		return engine.Scope{Name: name, ListenHost: "127.0.0.1", TargetHost: "host.docker.internal"}, nil
	}
	for _, c := range n.IPAM.Config {
		if c.Gateway.Is4() {
			gw := c.Gateway.String()
			return engine.Scope{Name: name, ListenHost: gw, TargetHost: gw}, nil
		}
	}
	return engine.Scope{}, fmt.Errorf("network %s has no IPv4 gateway", n.Name)
}

// RemoveScope removes the network.
func (e *Engine) RemoveScope(ctx context.Context, name string) error {
	return e.D.NetworkRemove(ctx, name)
}

// ListScopes maps the networks carrying the labels given to their labels.
func (e *Engine) ListScopes(ctx context.Context, labels ...string) (map[string]map[string]string, error) {
	return e.D.NetworkList(ctx, labels...)
}

// Join connects a container to the network under aliases.
func (e *Engine) Join(ctx context.Context, scope, id string, aliases ...string) error {
	return e.D.NetworkConnect(ctx, scope, id, aliases...)
}

// Leave disconnects a container from the network.
func (e *Engine) Leave(ctx context.Context, scope, id string) error {
	return e.D.NetworkDisconnect(ctx, scope, id)
}

// Members maps each IPv4 address on the network to its container's labels.
func (e *Engine) Members(ctx context.Context, scope string) (map[string]map[string]string, error) {
	return e.D.NetworkMembers(ctx, scope)
}

// StandIn runs a socat container holding s.Alias on s.Scope, with one
// socat per port forwarding to the node's listener.
func (e *Engine) StandIn(ctx context.Context, s engine.StandIn) error {
	img := s.Image
	if img == "" {
		img = e.HelperImage
	}
	if err := e.D.EnsureImage(ctx, img); err != nil {
		return fmt.Errorf("stand-in image: %w", err)
	}
	sc, err := e.EnsureScope(ctx, s.Scope, nil)
	if err != nil {
		return err
	}
	script := engine.StandInScript(sc.TargetHost, s.Targets, s.Secret)
	id, err := e.D.ContainerCreate(ctx, engine.Spec{
		Name: s.Name, Image: img, Entrypoint: []string{"sh", "-c"}, Cmd: []string{script},
		Labels: grouped(s.Labels), Scope: s.Scope, Aliases: append([]string{s.Alias}, s.Aliases...),
	})
	if err == nil {
		err = e.D.ContainerStart(ctx, id)
	}
	return err
}
