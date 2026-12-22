// Package dockerengine is engine.Engine on one Docker engine. Workloads are
// containers and scopes are bridge networks. A stand-in is a socat
// container on the scope's network that holds the service's alias and
// forwards each connection to the node's listener on the host.
//
// The package is a thin layer over package dockerapi. It turns Docker's
// types into the engine's and supplies the helper image that volume
// archives and stand-ins run in.
package dockerengine

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"maps"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"

	"displacer.sh/displacer/internal/dockerapi"
	"displacer.sh/displacer/internal/engine"
)

// Engine runs workloads on a Docker engine. Its methods are the
// [engine.Engine] methods of the same names, on containers, networks,
// volumes and images.
type Engine struct {
	// D is the engine's client.
	D *dockerapi.Client
	// HelperImage runs the throwaway containers that read and write
	// volumes, and stand-ins. It needs sh and socat.
	HelperImage string
}

var _ engine.Engine = (*Engine)(nil)

// New is an Engine on d.
func New(d *dockerapi.Client, helperImage string) *Engine {
	return &Engine{D: d, HelperImage: helperImage}
}

// Kind is "docker".
func (e *Engine) Kind() string { return "docker" }

// Caps says Docker does everything but size its volumes, and keeps
// synced source where this process can write its volumes' directories.
func (e *Engine) Caps() engine.Caps {
	return engine.Caps{BindMounts: true, Build: true, LocalImages: true, VolumeMoves: true, SyncedSource: true}
}

// Create creates a container from s, first making each volume the
// compose file names a driver, driver_opts or labels for: Docker would
// make it plain on its own.
func (e *Engine) Create(ctx context.Context, s engine.Spec) (string, error) {
	labels := map[string]string{}
	for _, k := range []string{engine.LabelPrefix + "project", engine.LabelPrefix + "node", engine.LabelPrefix + "owner"} {
		if v, ok := s.Labels[k]; ok {
			labels[k] = v
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.VolumeOptions)) {
		if err := e.D.VolumeEnsure(ctx, name, s.VolumeOptions[name], labels); err != nil {
			return "", fmt.Errorf("%s: %w", s.Name, err)
		}
	}
	s.Labels = grouped(s.Labels)
	id, err := e.D.ContainerCreate(ctx, s)
	if err != nil || len(s.Files) == 0 {
		return id, err
	}
	if err := e.D.CopyFiles(ctx, id, s.Files); err != nil {
		_ = e.D.ContainerRemove(ctx, id)
		return "", fmt.Errorf("%s: %w", s.Name, err)
	}
	return id, nil
}

// Start starts a container.
func (e *Engine) Start(ctx context.Context, id string) error { return e.D.ContainerStart(ctx, id) }

// Stop stops a container and keeps it. A container made with its own
// stop_grace_period gets that instead of timeout.
func (e *Engine) Stop(ctx context.Context, id string, timeout time.Duration) error {
	if ci, err := e.D.ContainerInspect(ctx, id); err == nil && ci.Config != nil && ci.Config.StopTimeout != nil {
		timeout = time.Duration(*ci.Config.StopTimeout) * time.Second
	}
	return e.D.ContainerStop(ctx, id, timeout)
}

// Remove force-removes a container, keeping its volumes.
func (e *Engine) Remove(ctx context.Context, id string) error { return e.D.ContainerRemove(ctx, id) }

// Inspect reports one container as a workload.
func (e *Engine) Inspect(ctx context.Context, id string) (engine.Workload, error) {
	ci, err := e.D.ContainerInspect(ctx, id)
	if err != nil {
		return engine.Workload{}, err
	}
	return fromInspect(ci), nil
}

// List reports every container carrying the labels given.
func (e *Engine) List(ctx context.Context, labels ...string) ([]engine.Workload, error) {
	cs, err := e.D.ContainerList(ctx, labels...)
	if err != nil {
		return nil, err
	}
	out := make([]engine.Workload, 0, len(cs))
	for _, c := range cs {
		out = append(out, fromSummary(c))
	}
	return out, nil
}

// Logs is the last tail lines of a container's output.
func (e *Engine) Logs(ctx context.Context, id string, tail int) (string, error) {
	return e.D.ContainerLogs(ctx, id, tail)
}

// Exec runs cmd in a container and waits for it.
func (e *Engine) Exec(ctx context.Context, id string, cmd, env []string) (engine.ExecResult, error) {
	return e.D.ContainerExec(ctx, id, cmd, env)
}

// ExecStream runs cmd in a container with stdin and stdout attached.
func (e *Engine) ExecStream(ctx context.Context, id string, cmd, env []string, stdin io.Reader, stdout io.Writer) error {
	return e.D.ContainerExecStream(ctx, id, cmd, env, stdin, stdout)
}

// Attach runs a command in a container with its output streamed.
func (e *Engine) Attach(ctx context.Context, id string, a engine.Attach, stdout, stderr io.Writer) (int, error) {
	tag := rand.Text()
	a.Env = append(slices.Clone(a.Env), engine.RunTagVar+"="+tag)
	code, err := e.D.ContainerExecAttach(ctx, id, a, stdout, stderr)
	if ctx.Err() != nil {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopRunWait)
		defer cancel()
		if serr := e.D.StopRun(sctx, id, e.HelperImage, tag); serr != nil {
			return code, fmt.Errorf("%w; and stopping the command: %w", ctx.Err(), serr)
		}
	}
	return code, err
}

// stopRunWait bounds stopping a cancelled run: the helper's start, and the
// script's grace before SIGKILL.
const stopRunWait = 30 * time.Second

// Usage reads a container's counters once.
func (e *Engine) Usage(ctx context.Context, id string) (engine.Usage, error) {
	return e.D.ContainerUsage(ctx, id)
}

// Running maps every running container's ID to its name.
func (e *Engine) Running(ctx context.Context) (map[string]string, error) { return e.D.Running(ctx) }

// VolumeNames lists every volume.
func (e *Engine) VolumeNames(ctx context.Context) ([]string, error) { return e.D.VolumeNames(ctx) }

// VolumeSizes maps each volume Docker measured to its size.
func (e *Engine) VolumeSizes(ctx context.Context) (map[string]int64, error) {
	return e.D.VolumeSizes(ctx)
}

// VolumeMeasure measures a volume with du in a helper container.
func (e *Engine) VolumeMeasure(ctx context.Context, name string) (int64, error) {
	return e.D.VolumeMeasure(ctx, name, e.HelperImage)
}

// VolumeInspect reports whether a volume exists and is empty.
func (e *Engine) VolumeInspect(ctx context.Context, name string) (engine.VolumeState, error) {
	return e.D.VolumeInspect(ctx, name, e.HelperImage)
}

// VolumeExists reports whether a volume exists.
func (e *Engine) VolumeExists(ctx context.Context, name string) (bool, error) {
	return e.D.VolumeExists(ctx, name)
}

// VolumeExport streams a volume as a tar archive.
func (e *Engine) VolumeExport(ctx context.Context, name string) (io.ReadCloser, error) {
	return e.D.VolumeExport(ctx, name, e.HelperImage)
}

// VolumeImport makes a volume from a tar archive. It ignores the scope,
// since a Docker volume works in any, and v's sizes, since a Docker volume
// has none.
func (e *Engine) VolumeImport(ctx context.Context, _, name string, v engine.NewVolume, r io.Reader) (int64, error) {
	return e.D.VolumeImport(ctx, name, e.HelperImage, v.Labels, r)
}

// VolumeRemove removes a volume.
func (e *Engine) VolumeRemove(ctx context.Context, name string) error {
	if err := e.D.RemoveSourceHelper(ctx, name); err != nil {
		return err
	}
	return e.D.VolumeRemove(ctx, name)
}

// Image reports a local image.
func (e *Engine) Image(ctx context.Context, ref string) (engine.ImageInfo, error) {
	return e.D.Image(ctx, ref)
}

// PullImage pulls ref with auth, for platform ("" is the engine's own).
func (e *Engine) PullImage(ctx context.Context, ref, auth, platform string) error {
	return e.D.PullImage(ctx, ref, auth, platform)
}

// EnsureImage pulls ref anonymously if it isn't here.
func (e *Engine) EnsureImage(ctx context.Context, ref string) error { return e.D.EnsureImage(ctx, ref) }

// ImagesInUse is the IDs of the images every container was made from.
func (e *Engine) ImagesInUse(ctx context.Context) (map[string]bool, error) {
	return e.D.ImagesInUse(ctx)
}

// ImageRemove untags ref and deletes the image if that was its last tag.
func (e *Engine) ImageRemove(ctx context.Context, ref string) error { return e.D.ImageRemove(ctx, ref) }

// ImageTags lists every image's tags.
func (e *Engine) ImageTags(ctx context.Context) ([]string, error) { return e.D.ImageTags(ctx) }

// ImageBuild builds b.Tag on the engine. It ignores b.Push, since a Docker
// build stays in the engine's own store.
func (e *Engine) ImageBuild(ctx context.Context, tarCtx io.Reader, b engine.Build) error {
	return e.D.ImageBuild(ctx, tarCtx, b)
}

// Info reports the engine's machine.
func (e *Engine) Info(ctx context.Context) (engine.Info, error) { return e.D.EngineInfo(ctx) }

// ID is the Docker engine's own ID.
func (e *Engine) ID(ctx context.Context) (string, error) { return e.D.EngineID(ctx) }

// DiskUsed is what the engine's images, containers, volumes and build
// cache take up.
func (e *Engine) DiskUsed(ctx context.Context) (uint64, error) { return e.D.DiskUsed(ctx) }

// hostLoopback reports whether Docker runs in a VM that forwards
// host.docker.internal to the host's loopback, as Docker Desktop and
// OrbStack do on macOS and Windows.
func hostLoopback() bool { return runtime.GOOS == "darwin" || runtime.GOOS == "windows" }

// fromInspect is a container as a workload.
func fromInspect(ci container.InspectResponse) engine.Workload {
	w := engine.Workload{ID: ci.ID, Name: strings.TrimPrefix(ci.Name, "/"), ImageID: ci.Image, Ports: map[int]string{}, Restarts: ci.RestartCount}
	if ci.Config != nil {
		w.Labels, w.Image = ci.Config.Labels, ci.Config.Image
	}
	if s := ci.State; s != nil {
		w.State, w.ExitCode = engine.State(s.Status), s.ExitCode
		if s.Health != nil {
			w.Health = string(s.Health.Status)
		}
	}
	for _, m := range ci.Mounts {
		if m.Type == mount.TypeVolume && m.RW {
			w.Volumes = append(w.Volumes, m.Name)
		}
	}
	if ns := ci.NetworkSettings; ns != nil {
		for _, n := range ns.Networks {
			if n != nil && n.IPAddress.IsValid() {
				w.IPs = append(w.IPs, n.IPAddress)
			}
		}
		for p, bs := range ns.Ports {
			if p.Proto() == "tcp" && len(bs) > 0 && bs[0].HostPort != "" {
				w.Ports[int(p.Num())] = "127.0.0.1:" + bs[0].HostPort
			}
		}
	}
	hostPorts(ci, w.Ports)
	return w
}

// fromSummary is a listed container as a workload: no exit code, health
// or addresses.
func fromSummary(c container.Summary) engine.Workload {
	name := ""
	if len(c.Names) > 0 {
		name = strings.TrimPrefix(c.Names[0], "/")
	}
	return engine.Workload{ID: c.ID, Name: name, Labels: c.Labels, Image: c.Image, ImageID: c.ImageID,
		State: engine.State(c.State), Status: c.Status}
}
