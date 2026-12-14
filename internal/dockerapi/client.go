// Package dockerapi is displacer's view of a Docker Engine. It puts the
// official client (github.com/moby/moby/client) behind the few operations
// a node needs and applies displacer's defaults in one place: ports
// published on loopback only, containers that restart unless stopped,
// and forced removal.
//
// It's the only package that touches the Docker client, and only package
// dockerengine uses it. Everything else sees an engine.Engine. Errors the
// engine reports as not found come back wrapped in [ErrNotFound].
package dockerapi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// Client is a Docker Engine connection.
type Client struct {
	api *client.Client
}

// ErrNotFound wraps the engine's not-found errors, so callers need not know
// the client's error types.
var ErrNotFound = engine.ErrNotFound

// New connects to host (unix:// or tcp://, as in DOCKER_HOST), or to the
// first local socket found when host is empty. The client negotiates the
// API version with the engine.
func New(host string) (*Client, error) {
	if host == "" {
		host = findSocket()
	}
	if host == "" {
		return nil, errors.New("no Docker socket found; set DOCKER_HOST")
	}
	api, err := client.New(client.WithHost(host))
	if err != nil {
		return nil, fmt.Errorf("docker client: %w", err)
	}
	return &Client{api: api}, nil
}

// findSocket is the first engine socket that exists: OrbStack, Docker
// Desktop, Colima, then the system one. Without a home directory, only the
// system socket can match.
func findSocket() string {
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".orbstack/run/docker.sock"),
		filepath.Join(home, ".docker/run/docker.sock"),
		filepath.Join(home, ".colima/default/docker.sock"),
		"/var/run/docker.sock",
	} {
		if _, err := os.Stat(p); err == nil {
			return "unix://" + p
		}
	}
	return ""
}

// Ping checks the engine answers.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.api.Ping(ctx, client.PingOptions{})
	return err
}

// Close releases the client's connections.
func (c *Client) Close() error { return c.api.Close() }

// wrap marks the engine's not-found errors with ErrNotFound.
func wrap(err error) error {
	if err != nil && cerrdefs.IsNotFound(err) {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return err
}
