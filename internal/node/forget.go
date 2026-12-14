package node

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/wire"
)

// ForgetBuilds deletes owner's builds of a project's gone instances
// (wire.ForgetBuilds): image tags on Docker, where a container still made
// from one keeps it; registry builds on an engine that keeps them in one
// (engine.BuildForgetter), which keeps what a workload runs. On a node
// that isn't owned, builds have no owner part, so a tag with a slash isn't
// one of them.
func (r *Runtime) ForgetBuilds(ctx context.Context, owner string, p wire.ForgetBuilds) (wire.ForgotBuilds, error) {
	match := func(tag string) bool {
		t := strings.TrimPrefix(tag, "docker.io/")
		if scoped := r.scopeImage(owner, ""); scoped != "" {
			rest, ok := strings.CutPrefix(t, scoped)
			if !ok {
				return false
			}
			t = rest
		} else if strings.Contains(t, "/") {
			return false
		}
		return p.Matches(t)
	}
	var out wire.ForgotBuilds
	if f, ok := r.Engine.(engine.BuildForgetter); ok {
		removed, err := f.ForgetBuilds(ctx, match, r.pushLogins(ctx))
		out.Removed = removed
		r.logForgot(removed)
		return out, err
	}
	tags, err := r.Engine.ImageTags(ctx)
	if err != nil {
		return out, err
	}
	var errs []error
	for _, t := range tags {
		if !match(t) {
			continue
		}
		err := r.Engine.ImageRemove(ctx, t)
		switch {
		case err == nil:
			out.Removed = append(out.Removed, t)
		case errors.Is(err, engine.ErrNotFound):
		case inUse(err):
		default:
			errs = append(errs, fmt.Errorf("image %s: %w", t, err))
		}
	}
	r.logForgot(out.Removed)
	return out, errors.Join(errs...)
}

// inUse reports Docker refusing to remove an image a container uses. Such
// an image stays until the container goes. Docker says so only in its
// message.
func inUse(err error) bool {
	s := err.Error()
	return strings.Contains(s, "conflict") || strings.Contains(s, "is using its referenced image")
}

// logForgot logs each build removed.
func (r *Runtime) logForgot(tags []string) {
	for _, t := range tags {
		r.opts.Log.Info("removed a gone instance's build", "image", t)
	}
}
