package node

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// RunService (re)creates the real container for a service and waits until
// it's ready, or until it exits for a job. With NoWait it returns once the
// container has started.
//
// It holds off pruning of warmed images until the container exists, so it
// never starts from an image pruned under it. It checks the owner's limits
// before pulling, so a pull that wouldn't fit isn't wasted. It wakes the
// service's sleeping dependencies first, since callers on this node reach
// them directly rather than through a proxy that would wake them, and
// waits for each only as far as its depends_on condition asks. One that
// isn't asleep is the caller's to wait for, so only a service_healthy one
// is waited for here, as is every one when the spec has no Conditions
// (an older laptop's, which waits for nothing more itself).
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
		if err := r.ensureUp(ctx, s.Project, d, needOf(s.Conditions, d), map[string]bool{}); err != nil && !errors.Is(err, engine.ErrNotFound) {
			return fmt.Errorf("%s depends on %s: %w", s.Service, d, err)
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
	if err := r.ownSources(ctx, s); err != nil {
		return err
	}
	ids, err := r.createService(ctx, s)
	unlock()
	if err != nil {
		return err
	}
	if s.NoWait { // the caller waits with WaitService where it needs to
		return nil
	}
	if s.Job {
		return r.waitDone(ctx, ids[0])
	}
	return r.waitAny(ctx, ids, r.waitReady)
}

// createService replaces a service's containers (one, or a set of
// replicas) and starts them, if its owner's limits leave room, returning
// their IDs in replica order. It finds the login to pull with (or the
// registry Build pushed to) before taking any lock, since finding a team
// login can take a while. It holds the service's sleep lock, so the old
// containers aren't being woken or put to sleep as they're replaced. Only
// the environment's name goes into the labels: its values go only into
// Env.
func (r *Runtime) createService(ctx context.Context, s wire.ServiceSpec) ([]string, error) {
	name := r.containerName(s.Project, s.Service, "service")
	n := r.replicaCount(s)
	files, err := secretFiles(s.Secrets)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Service, err)
	}
	var pullAuth, buildRegistry string
	if s.Pull {
		pullAuth = r.login(ctx, s.Image).Header()
	} else {
		prefix, login := r.buildTarget(ctx)
		buildRegistry, pullAuth = prefix, login.Header()
	}
	if err := r.sleep.lock(ctx, name); err != nil {
		return nil, err
	}
	defer r.sleep.unlock(name)
	old, err := r.oldSet(ctx, s.Project, s.Service, name)
	if err != nil {
		return nil, err
	}
	r.stopGracefully(ctx, old...) // before limitMu, so other starts don't wait for it
	r.limitMu.Lock()
	defer r.limitMu.Unlock()
	if err := r.fits(ctx, s.Project, s.Service, s.Memory*int64(n), s.NanoCPUs*int64(n), n); err != nil {
		return nil, err
	}
	for _, id := range old {
		if err := r.Engine.Remove(ctx, id); err != nil {
			return nil, err
		}
	}
	labels := r.labels(s.Project, s.Service, "service")
	labels[LabelMemory] = strconv.FormatInt(s.Memory, 10)
	labels[LabelCPUs] = strconv.FormatInt(s.NanoCPUs, 10)
	labels[LabelPorts] = joinInts(s.Ports)
	labels[LabelDepends] = strings.Join(s.DependsOn, ",")
	labels[LabelSleep] = s.Sleep
	if s.Conditions != nil {
		labels[LabelConditions] = joinConditions(s.Conditions)
	}
	if s.Job {
		labels[LabelJob] = "true"
	}
	if s.Restart != "" && !s.Job && !slices.Contains(r.Engine.Caps().Unsupported, unsupportedRestart) {
		labels[LabelRestart] = s.Restart
	} else {
		s.Restart = ""
	}
	if s.Fingerprint != "" {
		labels[LabelFingerprint] = s.Fingerprint
	}
	if s.Environment != "" {
		labels[LabelEnv] = s.Environment
	}
	spec := engine.Spec{
		Name: name, Image: s.Image, Cmd: s.Cmd, Entrypoint: s.Entrypoint, User: s.User, Env: s.Env,
		Labels: labels, Ports: s.Ports, Binds: s.Binds, Sources: s.Sources, VolumeRequests: s.VolumeRequests, Memory: s.Memory, NanoCPUs: s.NanoCPUs,
		Scope: r.netName(s.Project), Aliases: append([]string{s.Service}, s.Aliases...), Job: s.Job, Restart: engineRestart(s.Restart), Built: !s.Pull,
		PullAuth: pullAuth, BuildRegistry: buildRegistry, VolumeOptions: volumeOptions(s.VolumeOptions), Files: files,
	}
	if s.NetworkOf != "" {
		if err := r.joinNetworkOf(&spec, s); err != nil {
			return nil, err
		}
		labels[LabelNetworkOf] = s.NetworkOf
	}
	if s.NetworkMode != "" {
		outsideNetwork(&spec, s)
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
		spec.Health = &engine.Healthcheck{Test: h.Test, Interval: time.Duration(h.Interval), Timeout: time.Duration(h.Timeout), Retries: h.Retries,
			StartPeriod: time.Duration(h.StartPeriod), StartInterval: time.Duration(h.StartInterval)}
	}
	r.sleep.touch(name, time.Now())
	if n == 1 {
		id, err := r.Engine.Create(ctx, spec)
		if err != nil {
			return nil, err
		}
		return []string{id}, r.Engine.Start(ctx, id)
	}
	return r.createReplicas(ctx, spec, s, n)
}

// oldSet is what createService and RemoveService remove: the service's
// containers here, every replica of a set however many there were, and
// the first's name, which Remove takes whether it's there or not.
func (r *Runtime) oldSet(ctx context.Context, project, service, first string) ([]string, error) {
	ws, err := r.serviceWorkloads(ctx, project, service)
	if err != nil {
		return nil, err
	}
	out := []string{first}
	for _, w := range ws {
		if w.Name != first {
			out = append(out, w.ID)
		}
	}
	return out, nil
}

// createReplicas makes and starts n containers from spec, a service's
// set: each is spec with its own name, its replica labels, and its own
// alias besides the service's names. They share everything else, named
// volumes included, as compose's replicas do.
func (r *Runtime) createReplicas(ctx context.Context, spec engine.Spec, s wire.ServiceSpec, n int) ([]string, error) {
	ids := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		one := spec
		one.Name = replicaName(spec.Name, i)
		one.Labels = maps.Clone(spec.Labels)
		one.Labels[LabelReplica] = strconv.Itoa(i)
		one.Labels[LabelReplicas] = strconv.Itoa(n)
		one.Aliases = append(slices.Clone(spec.Aliases), replicaAlias(s, i)...)
		id, err := r.Engine.Create(ctx, one)
		if err != nil {
			return ids, fmt.Errorf("%s replica %d: %w", s.Service, i, err)
		}
		if err := r.Engine.Start(ctx, id); err != nil {
			return ids, fmt.Errorf("%s replica %d: %w", s.Service, i, err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// addImagePorts adds the TCP ports s's image exposes to s.Ports. On a
// compose network every one of them is reachable by the service's name,
// declared or not, so they're published like the declared ones: tunnel
// streams reach them, and the ports label tells the controller to stand in
// for them on other nodes (ContainerState.Ports). An image the engine
// can't read leaves s.Ports as the compose file has them. A service in
// another's network has no ports of its own.
func (r *Runtime) addImagePorts(ctx context.Context, s *wire.ServiceSpec) {
	if s.NetworkOf != "" || s.NetworkMode == engine.NetworkNone {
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
	n := r.replicaCount(s)
	return r.fits(ctx, s.Project, s.Service, s.Memory*int64(n), s.NanoCPUs*int64(n), n)
}

// notRunning says why a workload stopped: the engine's reason when it
// gives one for a dead workload (an image that won't pull), else what.
func notRunning(ci engine.Workload, what string) error {
	if ci.State == engine.StateDead && ci.Status != "" {
		return fmt.Errorf("%s: %s", ci.Name, ci.Status)
	}
	return fmt.Errorf("%s %s", ci.Name, what)
}

// RemoveService removes a service's container, letting it shut down
// first if it writes to a volume. For a member bound to the team's shared
// server, it ends their use of it instead. A service of the
// team's base is the team's, so a member's remove leaves it alone.
func (r *Runtime) RemoveService(ctx context.Context, ref wire.Ref) error {
	r.removeShared(ctx, ref)
	if _, ok := r.boundBase(ref.Project, ref.Service); ok {
		return nil
	}
	ids, err := r.oldSet(ctx, ref.Project, ref.Service, r.containerName(ref.Project, ref.Service, "service"))
	if err != nil {
		return err
	}
	r.stopGracefully(ctx, ids...)
	var errs []error
	for _, id := range ids {
		errs = append(errs, r.Engine.Remove(ctx, id))
	}
	return errors.Join(errs...)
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
	first := r.containerName(ref.Project, ref.Service, "service")
	if names := r.setOf(ctx, first); len(names) > 1 {
		return r.replicaLogs(ctx, ref.Service, names, tail), nil
	}
	out, err := r.Engine.Logs(ctx, first, tail)
	if errors.Is(err, engine.ErrNotFound) {
		return "", fmt.Errorf("%s is not running on node %s", ref.Service, r.Name)
	}
	return out, err
}

// replicaLogs is the recent output of each of a set's containers, each
// line led by the replica as compose leads it ("worker-2 | ").
func (r *Runtime) replicaLogs(ctx context.Context, service string, names []string, tail int) string {
	var b strings.Builder
	for i, n := range names {
		out, err := r.Engine.Logs(ctx, n, tail)
		if err != nil {
			out = err.Error()
		}
		prefix := fmt.Sprintf("%s-%d | ", service, i+1)
		for l := range strings.Lines(out) {
			b.WriteString(prefix + strings.TrimSuffix(l, "\n") + "\n")
		}
	}
	return b.String()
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
