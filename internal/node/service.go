package node

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// RunService (re)creates the real container for a service and waits until
// it's ready, or until it exits for a job.
//
// It holds off pruning of warmed images until the container exists, so it
// never starts from an image pruned under it. It checks the owner's limits
// before pulling, so a pull that wouldn't fit isn't wasted. It wakes the
// service's dependencies first, since callers on this node reach them
// directly rather than through a proxy that would wake them.
func (r *Runtime) RunService(ctx context.Context, s wire.ServiceSpec) error {
	env, err := r.withSecrets(ctx, s)
	if err != nil {
		return err
	}
	s.Env = env
	if _, _, err := r.ensureNetwork(ctx, s.Project); err != nil {
		return err
	}
	r.warm.starting.RLock()
	started := false
	unlock := func() {
		if !started {
			started = true
			r.warm.starting.RUnlock()
		}
	}
	defer unlock()
	r.opts.Limits.fill(&s, r.capped(r.owner(s.Project)))
	if err := r.fitsLocked(ctx, s); err != nil {
		return err
	}
	for _, d := range s.DependsOn {
		if err := r.ensureAwake(ctx, s.Project, d, map[string]bool{}); err != nil && !errors.Is(err, engine.ErrNotFound) {
			return fmt.Errorf("waking %s for %s: %w", d, s.Service, err)
		}
	}
	if s.Pull {
		if err := r.checkNotBuilt(ctx, s.Image); err != nil {
			return err
		}
		if err := r.ensureImageFor(ctx, s); err != nil {
			return fmt.Errorf("image %s: %w", s.Image, err)
		}
	}
	r.addImagePorts(ctx, &s)
	id, err := r.createService(ctx, s)
	unlock()
	if err != nil {
		return err
	}
	if s.Job {
		return r.waitDone(ctx, id)
	}
	return r.waitReady(ctx, id)
}

// createService replaces a service's container and starts it, if its
// owner's limits leave room. It finds the login to pull with (or the
// registry Build pushed to) before taking any lock, since finding a team
// login can take a while. It holds the service's sleep lock, so the old
// container isn't being woken or put to sleep as it's replaced. Only the
// environment's name goes into the labels: its values go only into Env.
func (r *Runtime) createService(ctx context.Context, s wire.ServiceSpec) (string, error) {
	name := r.containerName(s.Project, s.Service, "service")
	var pullAuth, buildRegistry string
	if s.Pull {
		pullAuth = r.login(ctx, s.Image).Header()
	} else {
		prefix, login := r.buildTarget(ctx)
		buildRegistry, pullAuth = prefix, login.Header()
	}
	if err := r.sleep.lock(ctx, name); err != nil {
		return "", err
	}
	defer r.sleep.unlock(name)
	r.limitMu.Lock()
	defer r.limitMu.Unlock()
	if err := r.fits(ctx, s.Project, s.Service, s.Memory, s.NanoCPUs, true); err != nil {
		return "", err
	}
	if err := r.Engine.Remove(ctx, name); err != nil {
		return "", err
	}
	labels := r.labels(s.Project, s.Service, "service")
	labels[LabelMemory] = strconv.FormatInt(s.Memory, 10)
	labels[LabelCPUs] = strconv.FormatInt(s.NanoCPUs, 10)
	labels[LabelPorts] = joinInts(s.Ports)
	labels[LabelDepends] = strings.Join(s.DependsOn, ",")
	labels[LabelSleep] = s.Sleep
	if s.Job {
		labels[LabelJob] = "true"
	}
	if s.Fingerprint != "" {
		labels[LabelFingerprint] = s.Fingerprint
	}
	if s.Environment != "" {
		labels[LabelEnv] = s.Environment
	}
	spec := engine.Spec{
		Name: name, Image: s.Image, Cmd: s.Cmd, Entrypoint: s.Entrypoint, User: s.User, Env: s.Env,
		Labels: labels, Ports: s.Ports, Binds: s.Binds, VolumeRequests: s.VolumeRequests, Memory: s.Memory, NanoCPUs: s.NanoCPUs,
		Scope: r.netName(s.Project), Aliases: append([]string{s.Service}, s.Aliases...), Job: s.Job, Built: !s.Pull,
		PullAuth: pullAuth, BuildRegistry: buildRegistry, VolumeOptions: volumeOptions(s.VolumeOptions),
	}
	if s.NetworkOf != "" {
		if err := r.joinNetworkOf(&spec, s); err != nil {
			return "", err
		}
		labels[LabelNetworkOf] = s.NetworkOf
	}
	if s.Run != nil {
		spec.Options = engine.Options(*s.Run)
		spec.Options.Labels = nil
		for k, v := range s.Run.Labels {
			if _, ok := labels[k]; !ok && !strings.HasPrefix(k, engine.LabelPrefix) {
				labels[k] = v
			}
		}
	}
	if h := s.Healthcheck; h != nil {
		spec.Health = &engine.Healthcheck{Test: h.Test, Interval: time.Duration(h.Interval), Timeout: time.Duration(h.Timeout), Retries: h.Retries}
	}
	id, err := r.Engine.Create(ctx, spec)
	if err != nil {
		return "", err
	}
	r.sleep.touch(name, time.Now())
	return id, r.Engine.Start(ctx, id)
}

// addImagePorts adds the TCP ports s's image exposes to s.Ports. On a
// compose network every one of them is reachable by the service's name,
// declared or not, so they're published like the declared ones: tunnel
// streams reach them, and the ports label tells the controller to stand in
// for them on other nodes (ContainerState.Ports). An image the engine
// can't read leaves s.Ports as the compose file has them. A service in
// another's network has no ports of its own.
func (r *Runtime) addImagePorts(ctx context.Context, s *wire.ServiceSpec) {
	if s.NetworkOf != "" {
		return
	}
	info, err := r.Engine.Image(ctx, s.Image)
	if err != nil {
		r.opts.Log.Debug("image ports", "image", s.Image, "err", err)
		return
	}
	s.Ports = mergePorts(s.Ports, info.Ports)
}

// mergePorts is the ports in a or b, sorted, each once.
func mergePorts(a, b []int) []int {
	if len(b) == 0 {
		return a
	}
	out := append(slices.Clone(a), b...)
	slices.Sort(out)
	return slices.Compact(out)
}

// ensureImageFor is EnsureImage by the service's pull_policy and platform.
func (r *Runtime) ensureImageFor(ctx context.Context, s wire.ServiceSpec) error {
	var how pullHow
	if s.Run != nil {
		how = pullHow{policy: s.Run.PullPolicy, platform: s.Run.Platform}
	}
	_, err := r.pullAs(ctx, s.Image, how)
	if err == nil {
		r.touchImage(s.Image, false)
	}
	return err
}

// fitsLocked is fits for a new service container, taking limitMu.
func (r *Runtime) fitsLocked(ctx context.Context, s wire.ServiceSpec) error {
	r.limitMu.Lock()
	defer r.limitMu.Unlock()
	return r.fits(ctx, s.Project, s.Service, s.Memory, s.NanoCPUs, true)
}

// waitReady waits for "healthy" when a healthcheck exists, else for the
// container to stay running for a moment.
func (r *Runtime) waitReady(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, r.opts.ReadyTimeout)
	defer cancel()
	var runningSince time.Time
	for {
		ci, err := r.Engine.Inspect(ctx, id)
		if err != nil {
			return err
		}
		switch {
		case ci.Health != "":
			switch ci.Health {
			case engine.HealthHealthy:
				return nil
			case engine.HealthUnhealthy:
				return fmt.Errorf("%s is unhealthy", ci.Name)
			}
		case ci.Running():
			if runningSince.IsZero() {
				runningSince = time.Now()
			} else if time.Since(runningSince) > time.Second {
				return nil
			}
		case ci.Stopped():
			return notRunning(ci, "exited")
		default:
			runningSince = time.Time{}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s not ready: %w", ci.Name, ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// notRunning says why a workload stopped: the engine's reason when it
// gives one for a dead workload (an image that won't pull), else what.
func notRunning(ci engine.Workload, what string) error {
	if ci.State == engine.StateDead && ci.Status != "" {
		return fmt.Errorf("%s: %s", ci.Name, ci.Status)
	}
	return fmt.Errorf("%s %s", ci.Name, what)
}

// RemoveService removes a service's container. For a member bound to the
// team's shared server, it ends their use of it instead. A service of the
// team's base is the team's, so a member's remove leaves it alone.
func (r *Runtime) RemoveService(ctx context.Context, ref wire.Ref) error {
	r.removeShared(ctx, ref)
	if _, ok := r.boundBase(ref.Project, ref.Service); ok {
		return nil
	}
	return r.Engine.Remove(ctx, r.containerName(ref.Project, ref.Service, "service"))
}

// Logs returns recent output of a service's real container on this node.
func (r *Runtime) Logs(ctx context.Context, ref wire.Ref) (string, error) {
	if b, ok := r.boundBase(ref.Project, ref.Service); ok {
		return "", errTeamBase(ref.Service, b)
	}
	if srv, ok := r.bound(ref.Project, ref.Service); ok {
		return "", errShared(ref.Service, srv)
	}
	tail := ref.Tail
	if tail <= 0 {
		tail = 200
	}
	out, err := r.Engine.Logs(ctx, r.containerName(ref.Project, ref.Service, "service"), tail)
	if errors.Is(err, engine.ErrNotFound) {
		return "", fmt.Errorf("%s is not running on node %s", ref.Service, r.Name)
	}
	return out, err
}

// Exec runs a command in a service's real container on this node.
// A sleeping service is woken first.
func (r *Runtime) Exec(ctx context.Context, p wire.ExecParams) (wire.ExecResult, error) {
	if b, ok := r.boundBase(p.Project, p.Service); ok {
		return wire.ExecResult{}, errTeamBase(p.Service, b)
	}
	if srv, ok := r.bound(p.Project, p.Service); ok {
		return wire.ExecResult{}, errShared(p.Service, srv)
	}
	err := r.ensureAwake(ctx, p.Project, p.Service, map[string]bool{})
	if errors.Is(err, engine.ErrNotFound) {
		return wire.ExecResult{}, fmt.Errorf("%s is not running on node %s", p.Service, r.Name)
	}
	if err != nil {
		return wire.ExecResult{}, err
	}
	res, err := r.Engine.Exec(ctx, r.containerName(p.Project, p.Service, "service"), p.Cmd, p.Env)
	if errors.Is(err, engine.ErrNotFound) {
		return wire.ExecResult{}, fmt.Errorf("%s is not running on node %s", p.Service, r.Name)
	}
	return wire.ExecResult{ExitCode: res.ExitCode, Stdout: res.Stdout, Stderr: res.Stderr}, err
}

// Build builds an image from a tar context. On an engine that runs builds
// from a registry, it pushes to the team registry the caller may use. Its
// base images are pulled with the logins the caller would pull them with.
func (r *Runtime) Build(ctx context.Context, tarCtx io.Reader, p wire.BuildParams) error {
	prefix, login := r.buildTarget(ctx)
	pull := func(ref string) string { return r.login(ctx, ref).Header() }
	return r.Engine.ImageBuild(ctx, tarCtx, engine.Build{Tag: p.Tag, Dockerfile: p.Dockerfile,
		Push: prefix, PushAuth: login.Header(), Args: p.Args, Target: p.Target, Login: pull})
}
