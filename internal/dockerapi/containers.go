package dockerapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// ContainerSpec is one container to create.
type ContainerSpec = engine.Spec

// Healthcheck is a compose healthcheck.
type Healthcheck = engine.Healthcheck

// ContainerCreate creates a container that restarts by its restart
// policy, unless stopped by default (a job never restarts), with each of its ports published on a random
// loopback port.
func (c *Client) ContainerCreate(ctx context.Context, s ContainerSpec) (string, error) {
	exposed := network.PortSet{}
	bindings := network.PortMap{}
	loopback := netip.MustParseAddr("127.0.0.1")
	for _, p := range s.Ports {
		port, ok := network.PortFrom(uint16(p), network.TCP)
		if !ok {
			return "", errors.New("invalid port " + strconv.Itoa(p))
		}
		exposed[port] = struct{}{}
		bindings[port] = []network.PortBinding{{HostIP: loopback}}
	}
	cfg := &container.Config{
		Image:        s.Image,
		Cmd:          s.Cmd,
		Entrypoint:   s.Entrypoint,
		User:         s.User,
		Env:          s.Env,
		Labels:       engine.Stamp(s.Labels),
		ExposedPorts: exposed,
	}
	if h := s.Health; h != nil {
		cfg.Healthcheck = &container.HealthConfig{Test: h.Test, Interval: h.Interval, Timeout: h.Timeout, Retries: h.Retries,
			StartPeriod: h.StartPeriod, StartInterval: h.StartInterval}
	}
	var netCfg *network.NetworkingConfig
	if s.Scope != "" {
		netCfg = &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{
			s.Scope: {Aliases: s.Aliases},
		}}
	}
	restart := restartPolicy(s)
	hc := &container.HostConfig{
		PortBindings:  bindings,
		Binds:         s.Binds,
		RestartPolicy: restart,
		Resources:     container.Resources{Memory: s.Memory, NanoCPUs: s.NanoCPUs},
	}
	if s.NetworkOf != "" {
		hc.NetworkMode = container.NetworkMode("container:" + s.NetworkOf)
		netCfg = nil
	}
	if s.NetworkMode != "" { // its ports are the host's own: nothing to publish
		hc.NetworkMode = container.NetworkMode(s.NetworkMode)
		hc.PortBindings, netCfg = nil, nil
	}
	if err := applyOptions(s.Options, cfg, hc); err != nil {
		return "", fmt.Errorf("%s: %w", s.Name, err)
	}
	platform, err := platformOf(s.Options.Platform)
	if err != nil {
		return "", fmt.Errorf("%s: %w", s.Name, err)
	}
	res, err := c.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name:             s.Name,
		Config:           cfg,
		HostConfig:       hc,
		NetworkingConfig: netCfg,
		Platform:         platform,
	})
	return res.ID, wrap(err)
}

// ContainerStart starts a created container.
func (c *Client) ContainerStart(ctx context.Context, id string) error {
	_, err := c.api.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return wrap(err)
}

// ContainerStop stops a running container, giving it timeout to exit
// before it is killed. It keeps the container, so ContainerStart brings it
// back, and "unless stopped" keeps Docker from restarting it meanwhile.
func (c *Client) ContainerStop(ctx context.Context, id string, timeout time.Duration) error {
	secs := int(timeout.Seconds())
	_, err := c.api.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: &secs})
	return wrap(err)
}

// ContainerRemove force-removes a container, keeping its volumes; a missing
// container is not an error.
func (c *Client) ContainerRemove(ctx context.Context, id string) error {
	_, err := c.api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
	if err = wrap(err); errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// ContainerInspect returns a container's details.
func (c *Client) ContainerInspect(ctx context.Context, id string) (container.InspectResponse, error) {
	res, err := c.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	return res.Container, wrap(err)
}

// ContainerList lists all containers, running or not, that carry every
// label given as "key=value".
func (c *Client) ContainerList(ctx context.Context, labels ...string) ([]container.Summary, error) {
	res, err := c.api.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", labels...),
	})
	return res.Items, wrap(err)
}

// ContainerLogs returns the last tail lines of a container's stdout and
// stderr, interleaved.
func (c *Client) ContainerLogs(ctx context.Context, id string, tail int) (string, error) {
	rc, err := c.api.ContainerLogs(ctx, id, client.ContainerLogsOptions{
		ShowStdout: true, ShowStderr: true, Tail: strconv.Itoa(tail),
	})
	if err != nil {
		return "", wrap(err)
	}
	defer func() { _ = rc.Close() }()
	var out bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, &out, rc); err != nil {
		return out.String(), err
	}
	return out.String(), nil
}

// PublishedPort is the loopback host port Docker published container port
// (TCP) on, or "" if it isn't published.
func PublishedPort(ci container.InspectResponse, port int) string {
	p, ok := network.PortFrom(uint16(port), network.TCP)
	if !ok || ci.NetworkSettings == nil {
		return ""
	}
	if b := ci.NetworkSettings.Ports[p]; len(b) > 0 {
		return b[0].HostPort
	}
	return ""
}

// restartPolicy is s's restart policy as Docker takes it: none for a job,
// unless-stopped when s names none.
func restartPolicy(s engine.Spec) container.RestartPolicy {
	if s.Job {
		return container.RestartPolicy{Name: container.RestartPolicyDisabled}
	}
	switch s.Restart.Policy {
	case engine.RestartNo:
		return container.RestartPolicy{Name: container.RestartPolicyDisabled}
	case engine.RestartAlways:
		return container.RestartPolicy{Name: container.RestartPolicyAlways}
	case engine.RestartOnFailure:
		return container.RestartPolicy{Name: container.RestartPolicyOnFailure, MaximumRetryCount: s.Restart.MaxRetries}
	}
	return container.RestartPolicy{Name: container.RestartPolicyUnlessStopped}
}
