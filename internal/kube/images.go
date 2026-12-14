package kube

import (
	"context"
	"strings"

	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// ImageTags returns the builds in the own registry, as the tags node knows
// them by (owner/displacer-<instance>-<service>:dev).
func (e *Engine) ImageTags(ctx context.Context) ([]string, error) {
	if e.build.push == "" {
		return nil, nil
	}
	t, _ := e.build.targetOf("", "")
	repos, err := e.ownRepos(ctx, t)
	if err != nil {
		return nil, err
	}
	ropts, err := t.remote(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, repo := range repos {
		r, err := t.parse(t.push + "/" + repo)
		if err != nil {
			return nil, err
		}
		tags, err := remote.List(r.Context(), ropts...)
		if isGone(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		for _, tag := range tags {
			if !strings.HasPrefix(tag, keepPrefix) {
				out = append(out, strings.TrimPrefix(repo, "displacer/")+":"+tag)
			}
		}
	}
	return out, nil
}

// ImageRemove deletes a build from the own registry (an owner's purge).
// The next prune collects its layers. Anything else, including a ref that
// isn't a build's name, is a no-op: the kubelet keeps pulled images.
func (e *Engine) ImageRemove(ctx context.Context, ref string) error {
	if e.build.push == "" {
		return nil
	}
	t, _ := e.build.targetOf("", "")
	r, err := t.parse(t.pushRef(ref))
	if err != nil {
		return nil
	}
	ropts, err := t.remote(ctx)
	if err != nil {
		return err
	}
	d, err := remote.Head(r, ropts...)
	if isGone(err) {
		return nil
	} else if err != nil {
		return err
	}
	err = remote.Delete(r.Context().Digest(d.Digest.String()), ropts...)
	if isGone(err) {
		return nil
	}
	return err
}
