package node

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/tunnel"
)

// Purged is what Purge removed of one person here. It holds counts and
// names, never a secret.
type Purged struct {
	Projects   []string `json:"projects,omitempty"` // their own names for them, sorted
	Containers int      `json:"containers"`         // services, proxies and forks, asleep ones included
	Networks   int      `json:"networks"`
	Volumes    int      `json:"volumes"`
	Images     int      `json:"images"`    // tags of images built here for them
	Databases  int      `json:"databases"` // on the team's servers here
	Roles      int      `json:"roles"`     // their roles on those servers
	Bindings   int      `json:"bindings"`  // shared-server and team-base bindings
	Streams    int      `json:"streams"`   // open streams closed
}

// Purge removes everything of owner's on this machine, for when someone
// leaves the team. It's idempotent: a second run finds nothing and removes
// nothing. An error says what couldn't be removed. What could was, and a
// later Purge tries again. Refusing owner's next streams is the caller's
// (Authorize) to do first. Their databases go first, while the servers
// holding them still run.
func (r *Runtime) Purge(ctx context.Context, owner string) (Purged, error) {
	if !r.opts.Owned {
		return Purged{}, errors.New("purge: this machine runs only its own user's projects")
	}
	if len(owner) != tunnel.OwnerIDLen || strings.Trim(owner, "0123456789abcdef") != "" {
		return Purged{}, fmt.Errorf("purge: %q isn't an owner ID", owner)
	}
	var out Purged
	out.Streams = r.streams.cut(func(s *sessionStreams) bool { return s.owner == owner })
	errs := []error{r.purgeDatabases(ctx, owner, &out)}
	if r.opts.Teams != nil {
		out.Bindings = len(r.opts.Teams.BindingsOf(owner)) + len(r.opts.Teams.BaseBindingsOf(owner))
	}
	projects, err := r.ownerProjects(ctx, owner, &out)
	errs = append(errs, err)
	for _, p := range projects {
		_, own := r.unscope(p)
		out.Projects = append(out.Projects, own)
		errs = append(errs, r.Teardown(ctx, p))
	}
	errs = append(errs, r.purgeVolumes(ctx, owner, &out), r.purgeImages(ctx, owner, &out))
	if r.opts.Teams != nil {
		n, err := r.opts.Teams.Forget(owner)
		out.Bindings += n
		errs = append(errs, err)
	}
	err = errors.Join(errs...)
	r.opts.Log.Info("purged a person", "owner", owner, "projects", len(out.Projects), "containers", out.Containers,
		"volumes", out.Volumes, "databases", out.Databases, "streams", out.Streams, "complete", err == nil)
	return out, err
}

// ownerProjects is every project of owner's here, as this machine names
// them: those with containers, networks, proxies or bindings. It counts
// their containers and networks into out. A project goes on the list only
// if its scoped name is owner's, whatever a label says.
func (r *Runtime) ownerProjects(ctx context.Context, owner string, out *Purged) ([]string, error) {
	set := map[string]bool{}
	cs, err := r.Engine.List(ctx, LabelOwner+"="+owner, LabelNode+"="+r.Name)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		set[c.Labels[LabelProject]] = true
	}
	out.Containers = len(cs)
	nets, err := r.Engine.ListScopes(ctx, LabelNode+"="+r.Name)
	if err != nil {
		return nil, err
	}
	for _, labels := range nets {
		if p := labels[LabelProject]; r.owner(p) == owner {
			set[p] = true
			out.Networks++
		}
	}
	r.mu.Lock()
	for k := range r.proxies {
		p, _, _ := cutLast(k, "/")
		set[p] = true
	}
	r.mu.Unlock()
	if r.opts.Teams != nil {
		for _, b := range r.opts.Teams.BindingsOf(owner) {
			p, _, _ := cutLast(b, "/")
			set[p] = true
		}
		for _, p := range r.opts.Teams.BaseBindingsOf(owner) {
			set[p] = true
		}
	}
	var ps []string
	for p := range set {
		if r.owner(p) == owner {
			ps = append(ps, p)
		}
	}
	slices.Sort(ps)
	return ps, nil
}

// purgeVolumes removes owner's volumes: dx_<owner>.<project>_… (scopeVolume).
func (r *Runtime) purgeVolumes(ctx context.Context, owner string, out *Purged) error {
	names, err := r.Engine.VolumeNames(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, v := range names {
		if !strings.HasPrefix(v, "dx_"+owner+".") {
			continue
		}
		if err := r.Engine.VolumeRemove(ctx, v); err != nil {
			errs = append(errs, fmt.Errorf("volume %s: %w", v, err))
			continue
		}
		out.Volumes++
	}
	return errors.Join(errs...)
}

// purgeImages untags the images built here for owner (scopeImage): what
// their checkout's code made.
func (r *Runtime) purgeImages(ctx context.Context, owner string, out *Purged) error {
	tags, err := r.Engine.ImageTags(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, t := range tags {
		if !strings.HasPrefix(t, owner+"/") && !strings.HasPrefix(t, "docker.io/"+owner+"/") {
			continue
		}
		if err := r.Engine.ImageRemove(ctx, t); err != nil {
			errs = append(errs, fmt.Errorf("image %s: %w", t, err))
			continue
		}
		out.Images++
	}
	return errors.Join(errs...)
}
