package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/wire"
)

// Place moves svc to node pl (a node name, local or remote), or redeploys
// it where it is. In an overlay svc must be forked. A base's overlays then
// follow it.
func (c *Controller) Place(ctx context.Context, svc, pl string) (PlaceResult, error) {
	return c.PlaceWith(ctx, svc, pl, PlaceOptions{})
}

// PlaceWith is Place with options. A service with named volumes takes
// their data with it unless opts.Fresh (see volumes.go, move.go).
// With Own or Shared and no placement, svc stays where it is. A base's
// service that leaves the team's server goes to a server of this person's
// own, with their data.
func (c *Controller) PlaceWith(ctx context.Context, svc, pl string, opts PlaceOptions) (PlaceResult, error) {
	// A move belongs to the daemon, not to whoever asked for it: a client
	// that hangs up (the app's request timing out mid-copy) must not leave
	// a service half moved, so the move runs to the end or rolls back.
	ctx = context.WithoutCancel(ctx)
	if c.proj.Services[svc] == nil {
		return PlaceResult{}, fmt.Errorf("unknown service %q", svc)
	}
	if err := c.errJob(svc); err != nil {
		return PlaceResult{}, err
	}
	if pl == "" && (opts.Own || opts.Shared) {
		pl = c.placementOf(svc)
		if c.IsOverlay() && !c.forked(svc) {
			pl = c.base.placementOf(svc)
		}
		if opts.Shared && pl == c.localName() {
			pl = compose.PlacementRemote
		}
	}
	if err := c.errTeamPlace(svc); err != nil {
		return PlaceResult{}, err
	}
	to, err := c.resolve(pl)
	if err != nil {
		return PlaceResult{}, err
	}
	if err := c.validate(ctx, svc, to); err != nil {
		return PlaceResult{}, err
	}
	if _, ok := c.sharedOf(svc); ok && !c.IsOverlay() && !opts.Shared && to != c.placementOf(svc) {
		opts.Own = true
	}
	if opts.Own || opts.Shared {
		return c.placeOwnOrShared(ctx, svc, to, opts)
	}
	if !c.forked(svc) {
		return PlaceResult{}, fmt.Errorf("%s isn't forked in this worktree, so it runs in the base; fork it (`displacer fork %s`) or move it in the base", svc, svc)
	}
	note := c.sharedMove(ctx, svc, to, &opts)
	res, err := c.place(ctx, svc, to, opts)
	if note != "" {
		res.Notes = append(res.Notes, note)
	}
	if err == nil {
		res.Notes = append(res.Notes, c.specWarnings(ctx, svc, to)...)
	}
	if err == nil && res.From != res.To && c.proj.Services[svc].HostNetwork() {
		res.Notes = append(res.Notes, hostMoveNote(svc, to))
	}
	if err == nil && !c.IsOverlay() && res.From != res.To {
		c.retargetOverlays(ctx)
	}
	return res, err
}

// place moves svc to node to, or rebuilds and restarts it where it is. svc
// is busy until it runs there, so a page opened mid-move shows it on its
// way rather than missing on the target. If the reconcile fails, svc goes
// back to where it was.
func (c *Controller) place(ctx context.Context, svc, to string, opts PlaceOptions) (PlaceResult, error) {
	c.placeMu.Lock()
	defer c.placeMu.Unlock()
	from := c.placementOf(svc)
	res := PlaceResult{Service: svc, From: from, To: to}
	t0 := time.Now()
	if from != to && !c.reachable(from) {
		res, err := c.placeAway(ctx, res, svc, from, to)
		res.Duration = time.Since(t0).Round(time.Millisecond).String()
		return res, err
	}
	if from != to {
		kept, err := c.keepAside(ctx, svc, to)
		if err != nil {
			c.say(Event{Kind: KindMove, Service: svc, From: from, To: to, Outcome: OutcomeFailed, Error: err.Error()},
				"%s: not moving to %s: %v", svc, to, err)
			return res, err
		}
		if err := c.clearLeftovers(ctx, to); err != nil {
			c.say(Event{Kind: KindMove, Service: svc, From: from, To: to, Outcome: OutcomeFailed, Error: err.Error()},
				"%s: not moving to %s: %v", svc, to, err)
			return res, err
		}
		m, notes, err := c.planVolumes(ctx, svc, from, to, opts.Fresh)
		if te := (*takenError)(nil); opts.KeepAside && errors.As(err, &te) {
			var more []string
			if more, err = c.keepTaken(ctx, svc, to, te.volumes); err == nil {
				kept = append(kept, more...)
				m, notes, err = c.planVolumes(ctx, svc, from, to, opts.Fresh)
			}
		}
		res.Notes = append(kept, notes...)
		if m == nil && err == nil {
			m = hostMove(c.proj.Services[svc], from, to)
		}
		if err != nil {
			c.say(Event{Kind: KindMove, Service: svc, From: from, To: to, Outcome: OutcomeFailed, Error: err.Error()},
				"%s: not moving to %s: %v", svc, to, err)
			return res, err
		}
		if m != nil {
			res, err = c.moveWithData(ctx, res, m)
			res.Duration = time.Since(t0).Round(time.Millisecond).String()
			if err == nil || c.placementOf(svc) == to {
				c.noteMoved(from, to, svc, opts.home)
				_ = c.saveState()
			}
			return res, err
		}
	}
	verb, kind := "moving to ", ChangeMove
	if from == to {
		verb, kind = "redeploying on ", ChangeRebuild
	}
	ch := Change{Kind: kind, Service: svc, From: from, To: to, Outcome: OutcomeStarted}
	c.changed(ch, "%s: %s%s", svc, verb, to)
	c.setBusy(svc, verb+to)
	defer c.setBusy(svc, "")
	if from != to && to != c.localName() {
		c.readyImages(ctx, svc, to)
	}
	c.mu.Lock()
	c.placement[svc] = to
	if from == to {
		delete(c.running, slot(to, svc))
	}
	c.mu.Unlock()
	if err := c.reconcile(ctx); err != nil {
		ch.Outcome, ch.Error = OutcomeFailed, err.Error()
		c.changed(ch, "%s: failed: %v", svc, err)
		if from != to {
			c.mu.Lock()
			c.placement[svc] = from
			c.mu.Unlock()
			if rerr := c.reconcile(ctx); rerr != nil {
				c.say(Event{Service: svc, To: from, Outcome: OutcomeFailed, Error: rerr.Error()}, "%s: restoring it on %s: %v", svc, from, rerr)
			}
		}
		return res, err
	}
	c.noteMoved(from, to, svc, opts.home)
	if err := c.saveState(); err != nil {
		return res, err
	}
	res.Duration = time.Since(t0).Round(time.Millisecond).String()
	ch.Outcome, ch.Duration = OutcomeDone, res.Duration
	c.changed(ch, "%s: now on %s (%s)", svc, to, res.Duration)
	return res, nil
}

func (c *Controller) imageTag(s *compose.Service) string { return ImageTag(c.id, s) }

// ImageTag is the image a service of instance id runs: its own, or the
// tag displacer builds it under.
func ImageTag(id string, s *compose.Service) string {
	if s.Image != "" {
		return s.Image
	}
	return "displacer-" + strings.ReplaceAll(id, ".", "-") + "-" + s.Name + ":dev"
}

func (c *Controller) serviceSpec(svc string) wire.ServiceSpec {
	spec := SpecFor(c.proj, c.id, svc)
	c.mu.RLock()
	spec.Env = c.databaseEnv(svc, spec.Env)
	c.mu.RUnlock()
	return spec
}

// SpecFor is service svc of project p as instance id runs it, before
// any database rewriting: one planner for every instance, a team base on
// an agent included.
func SpecFor(p *compose.Project, id, svc string) wire.ServiceSpec {
	s := p.Services[svc]
	spec := wire.ServiceSpec{
		Project: id, Service: svc, Image: ImageTag(id, s), Pull: s.Build == nil,
		Cmd: s.Command, Entrypoint: s.Entrypoint, User: s.User, Env: slices.Clone(s.Env), Ports: s.Ports,
		DependsOn: s.DependsOn, Sleep: s.Sleep, Memory: s.Memory, NanoCPUs: int64(s.CPUs * 1e9),
		Job: s.IsJob(), Run: s.Run, NetworkOf: s.NetworkOf, NetworkMode: s.NetworkMode, Aliases: s.Aliases, Secrets: secretFiles(s),
		Conditions: dependsConditions(p, svc),
	}
	if s.Replicas > 1 {
		spec.Replicas, spec.ReplicaAliases = s.Replicas, s.ReplicaAliases(p.Name)
	}
	if !s.IsJob() {
		spec.Restart = s.Restart
	}
	for i, v := range s.Volumes {
		src := v.Source
		if !v.Bind {
			src = volumeNameFor(id, svc, i, v)
			if v.Size > 0 {
				if spec.VolumeRequests == nil {
					spec.VolumeRequests = map[string]int64{}
				}
				spec.VolumeRequests[src] = v.Size
			}
			if !v.Made.Zero() {
				if spec.VolumeOptions == nil {
					spec.VolumeOptions = map[string]wire.VolumeOptions{}
				}
				spec.VolumeOptions[src] = v.Made
			}
		}
		b := src + ":" + v.Target
		var opts []string
		if v.RO {
			opts = append(opts, "ro")
		}
		if v.NoCopy && !v.Bind {
			opts = append(opts, "nocopy")
		}
		if len(opts) > 0 {
			b += ":" + strings.Join(opts, ",")
		}
		spec.Binds = append(spec.Binds, b)
	}
	if h := s.Healthcheck; h != nil {
		spec.Healthcheck = &wire.Healthcheck{Test: h.Test, Interval: int64(h.Interval), Timeout: int64(h.Timeout), Retries: h.Retries,
			StartPeriod: int64(h.StartPeriod), StartInterval: int64(h.StartInterval)}
	}
	return spec
}

func (c *Controller) build(ctx context.Context, n Node, s *compose.Service, tag string) error {
	tarCtx, err := TarContext(s.Build.Context, s.Build.Dockerfile)
	if err != nil {
		return fmt.Errorf("build context for %s: %w", s.Name, err)
	}
	defer func() { _ = tarCtx.Close() }()
	return n.Build(ctx, BuildParamsFor(s, tag), tarCtx)
}

// BuildParamsFor is the build of s, tagged tag.
func BuildParamsFor(s *compose.Service, tag string) wire.BuildParams {
	return wire.BuildParams{Tag: tag, Dockerfile: s.Build.Dockerfile, Args: s.Build.Args, Target: s.Build.Target}
}

// dependsConditions is each of svc's depends_on condition, for a node
// waking them (wire.ServiceSpec.Conditions): nil when it has none.
func dependsConditions(p *compose.Project, svc string) map[string]string {
	s := p.Services[svc]
	if len(s.DependsOn) == 0 {
		return nil
	}
	out := make(map[string]string, len(s.DependsOn))
	for _, d := range s.DependsOn {
		switch {
		case slices.Contains(s.Healthy, d):
			out[d] = wire.DependsHealthy
		case slices.Contains(p.Services[d].JobFor, svc):
			out[d] = wire.DependsCompleted
		default:
			out[d] = wire.DependsStarted
		}
	}
	return out
}
