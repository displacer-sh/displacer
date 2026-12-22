package dockerapi

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"displacer.sh/displacer/internal/engine"
)

// Engine is what an engine says about the machine it runs on.
type Engine = engine.Info

// EngineInfo describes the engine's machine.
func (c *Client) EngineInfo(ctx context.Context) (Engine, error) {
	res, err := c.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return Engine{}, wrap(err)
	}
	in := res.Info
	return Engine{CPUs: in.NCPU, MemTotal: uint64(max(in.MemTotal, 0)), RootDir: in.DockerRootDir, Arch: engine.GoArch(in.Architecture)}, nil
}

// Running maps the IDs of running containers to their names.
func (c *Client) Running(ctx context.Context) (map[string]string, error) {
	res, err := c.api.ContainerList(ctx, client.ContainerListOptions{})
	if err != nil {
		return nil, wrap(err)
	}
	out := make(map[string]string, len(res.Items))
	for _, it := range res.Items {
		name := ""
		if len(it.Names) > 0 {
			name = strings.TrimPrefix(it.Names[0], "/")
		}
		out[it.ID] = name
	}
	return out, nil
}

// Usage is one container's counters at one moment.
type Usage = engine.Usage

// ContainerUsage reads a container's counters once, without waiting for a
// second sample: callers keep the last one and work out rates themselves.
func (c *Client) ContainerUsage(ctx context.Context, id string) (Usage, error) {
	res, err := c.api.ContainerStats(ctx, id, client.ContainerStatsOptions{})
	if err != nil {
		return Usage{}, wrap(err)
	}
	defer func() { _ = res.Body.Close() }()
	var s container.StatsResponse
	if err := json.NewDecoder(res.Body).Decode(&s); err != nil {
		return Usage{}, err
	}
	return usageOf(s), nil
}

// usageOf turns one stats sample into Usage. Memory is what `docker stats`
// shows: usage less inactive file cache, which cgroup v2 reports as
// inactive_file and cgroup v1 as total_inactive_file.
func usageOf(s container.StatsResponse) Usage {
	u := Usage{Read: s.Read, CPU: s.CPUStats.CPUUsage.TotalUsage, Online: int(s.CPUStats.OnlineCPUs)}
	cache := s.MemoryStats.Stats["inactive_file"]
	if v, ok := s.MemoryStats.Stats["total_inactive_file"]; ok && cache == 0 {
		cache = v
	}
	if s.MemoryStats.Usage > cache {
		u.Mem = s.MemoryStats.Usage - cache
	}
	for _, n := range s.Networks {
		u.RxB += n.RxBytes
		u.TxB += n.TxBytes
	}
	return u
}

// DiskUsed is how much the engine's images, containers, volumes and build
// cache take. The engine walks its data to answer, so it can take seconds.
func (c *Client) DiskUsed(ctx context.Context) (uint64, error) {
	res, err := c.api.DiskUsage(ctx, client.DiskUsageOptions{Containers: true, Images: true, Volumes: true, BuildCache: true})
	if err != nil {
		return 0, wrap(err)
	}
	total := res.Images.TotalSize + res.Containers.TotalSize + res.Volumes.TotalSize + res.BuildCache.TotalSize
	return uint64(max(total, 0)), nil
}

// NetworkMembers maps each IPv4 address on a network to the labels of the
// container holding it.
func (c *Client) NetworkMembers(ctx context.Context, network string) (map[string]map[string]string, error) {
	res, err := c.api.ContainerList(ctx, client.ContainerListOptions{
		Filters: make(client.Filters).Add("network", network),
	})
	if err != nil {
		return nil, wrap(err)
	}
	out := map[string]map[string]string{}
	for _, it := range res.Items {
		if it.NetworkSettings == nil {
			continue
		}
		if ep := it.NetworkSettings.Networks[network]; ep != nil && ep.IPAddress.IsValid() {
			out[ep.IPAddress.String()] = it.Labels
		}
	}
	return out, nil
}
