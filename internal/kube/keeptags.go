package kube

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// Keep tags in team registries. Each cluster tags the team builds its
// workloads run as keep-<cluster>-<digest>, so a replaced build stays
// while any cluster runs it. A cluster lets go of only its own tags:
// each pass it releases those whose build it no longer runs, in every
// repository it ever put one in. A build is held while any keep tag
// points at it.
//
// The registry API can't delete a tag on its own, only a manifest with
// all its tags. So a tag is released by pointing it at a small
// placeholder manifest, then deleting the placeholder. A registry that
// refuses deletes keeps the placeholder tagged; the build itself is free
// for the registry's rule for untagged images.
//
// Keep tags without a cluster (keep-<digest>, from before) are released
// too, once this cluster has its own in place: a cluster that still runs
// such a build writes its own tag on its next pass.

// keepTag returns this cluster's keep tag for digest.
func (e *Engine) keepTag(digest string) string {
	if e.cluster == "" {
		return keepPrefix + shortDigest(digest)
	}
	return keepPrefix + e.cluster + "-" + shortDigest(digest)
}

// ownKeep reports whether tag is one of this cluster's keep tags, or an
// unnamed one from before clusters were named, which this cluster may
// release. An unnamed cluster can't tell its own tags from another's, so
// it owns none.
func (e *Engine) ownKeep(tag string) bool {
	rest, ok := strings.CutPrefix(tag, keepPrefix)
	if !ok {
		return false
	}
	if e.cluster == "" {
		return false
	}
	if strings.HasPrefix(rest, e.cluster+"-") {
		return true
	}
	return !strings.Contains(rest, "-")
}

// placeholder returns the digest a released keep tag points at until it's
// deleted: the empty image's.
func placeholder() (string, error) {
	d, err := empty.Image.Digest()
	return d.String(), err
}

// heldBy reports whether :dev (current) or any keep tag (kept) in repo
// points at digest.
func heldBy(ctx context.Context, t target, repo, digest string) (current, kept bool, err error) {
	r, err := t.parse(repo)
	if err != nil {
		return false, false, err
	}
	ropts, err := t.remote(ctx)
	if err != nil {
		return false, false, err
	}
	tags, err := remote.List(r.Context(), ropts...)
	if isGone(err) {
		return false, false, nil
	} else if err != nil {
		return false, false, err
	}
	short := shortDigest(digest)
	for _, tag := range tags {
		keeps := strings.HasPrefix(tag, keepPrefix) && strings.HasSuffix(tag, short)
		if tag != "dev" && !keeps {
			continue
		}
		d, err := tagDigest(ctx, t, repo, tag)
		if err != nil {
			return false, false, err
		}
		if d == digest && tag == "dev" {
			current = true
		} else if d == digest {
			kept = true
		}
	}
	return current, kept, nil
}

// releaseKeeps lets go of this cluster's keep tags on builds its
// workloads no longer run, and forgets repositories left with none. A
// repository whose login is gone for now is skipped.
func (e *Engine) releaseKeeps(ctx context.Context, used map[string]map[string]bool, push map[string]string) error {
	if e.cluster == "" {
		return nil
	}
	b := &e.replaced
	b.mu.Lock()
	b.load()
	repos := append([]keptRepo(nil), b.kept...)
	b.mu.Unlock()

	var errs []error
	done := map[keptRepo]bool{}
	for _, k := range repos {
		auth, ok := push[k.Prefix]
		if !ok {
			continue
		}
		t, _ := e.build.targetOf(k.Prefix, auth)
		left, err := e.releaseIn(ctx, t, k.Repo, used[k.Repo])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", k.Repo, err))
			continue
		}
		if !left {
			done[k] = true
		}
	}
	if len(done) > 0 {
		b.mu.Lock()
		b.kept = keepIf(b.kept, func(k keptRepo) bool { return !done[k] })
		errs = append(errs, b.save())
		b.mu.Unlock()
	}
	return errors.Join(errs...)
}

// releaseIn releases this cluster's keep tags in repo that point at no
// digest in used, and says whether any of its keep tags are left.
func (e *Engine) releaseIn(ctx context.Context, t target, repo string, used map[string]bool) (bool, error) {
	r, err := t.parse(repo)
	if err != nil {
		return false, err
	}
	ropts, err := t.remote(ctx)
	if err != nil {
		return false, err
	}
	tags, err := remote.List(r.Context(), ropts...)
	if isGone(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	hold, err := placeholder()
	if err != nil {
		return false, err
	}
	left, released := false, false
	for _, tag := range tags {
		if !e.ownKeep(tag) {
			continue
		}
		d, err := tagDigest(ctx, t, repo, tag)
		if err != nil {
			return true, err
		}
		switch {
		case d == "" || d == hold:
			// Gone, or released before on a registry that keeps the
			// placeholder.
		case used[d] && strings.HasPrefix(tag, keepPrefix+e.cluster+"-"):
			left = true
		default:
			if err := remote.Write(r.Context().Tag(tag), empty.Image, ropts...); err != nil {
				return true, fmt.Errorf("releasing %s: %w", tag, err)
			}
			released = true
		}
	}
	if !released {
		return left, nil
	}
	err = e.deleteBuild(ctx, t, repo, hold)
	if errors.Is(err, errNoDelete) {
		return left, e.warnOnce(t.registryHost(), err)
	}
	return left, err
}
