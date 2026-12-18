package dockerapi

import (
	"context"
	"errors"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// NetworkInspect returns a network by name or ID.
func (c *Client) NetworkInspect(ctx context.Context, name string) (network.Inspect, error) {
	res, err := c.api.NetworkInspect(ctx, name, client.NetworkInspectOptions{})
	return res.Network, wrap(err)
}

// EnsureNetwork creates a bridge network if missing and returns it. Services
// of a project start together, so another may create it first: a create
// that fails while the network is there anyway is no failure.
func (c *Client) EnsureNetwork(ctx context.Context, name string, labels map[string]string) (network.Inspect, error) {
	n, err := c.NetworkInspect(ctx, name)
	if !errors.Is(err, ErrNotFound) {
		return n, err
	}
	if _, err := c.api.NetworkCreate(ctx, name, client.NetworkCreateOptions{Driver: "bridge", Labels: engine.Stamp(labels)}); err != nil {
		if n, ierr := c.NetworkInspect(ctx, name); ierr == nil {
			return n, nil
		}
		return network.Inspect{}, err
	}
	return c.NetworkInspect(ctx, name)
}

// NetworkRemove removes a network; a missing one is not an error.
func (c *Client) NetworkRemove(ctx context.Context, name string) error {
	_, err := c.api.NetworkRemove(ctx, name, client.NetworkRemoveOptions{})
	if err = wrap(err); errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// NetworkConnect attaches a running container to a network under aliases.
// A container already attached is left as it is.
func (c *Client) NetworkConnect(ctx context.Context, name, container string, aliases ...string) error {
	n, err := c.NetworkInspect(ctx, name)
	if err != nil {
		return err
	}
	for _, ep := range n.Containers {
		if ep.Name == container {
			return nil
		}
	}
	_, err = c.api.NetworkConnect(ctx, name, client.NetworkConnectOptions{Container: container,
		EndpointConfig: &network.EndpointSettings{Aliases: aliases}})
	return wrap(err)
}

// NetworkDisconnect detaches a container from a network; either missing is
// not an error.
func (c *Client) NetworkDisconnect(ctx context.Context, name, container string) error {
	n, err := c.NetworkInspect(ctx, name)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, ep := range n.Containers {
		if ep.Name == container {
			_, err := c.api.NetworkDisconnect(ctx, name, client.NetworkDisconnectOptions{Container: container, Force: true})
			return wrap(err)
		}
	}
	return nil
}
