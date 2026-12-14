package kube

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

// Pruning team registries. Several clusters can push to one, and none
// knows what the others run, so nothing here deletes by "unused". What
// can go is a build that a newer push to the same tag replaced:
//
//  1. When this agent pushes a build over an older one, it records the
//     older digest (replacedBook, kept in the agent's state).
//  2. Every pass, each cluster tags what its workloads run from a team
//     registry if :dev no longer points at it (keep-<digest>). A move
//     that failed halfway leaves the source running a build the target
//     just replaced; this keeps it.
//  3. A recorded build is deleted after teamGrace, far longer than a
//     pass, unless a keep tag or :dev points at it by then.
//
// The delete goes through the registry API where the registry takes it
// (Docker Hub, Artifact Registry, ACR, Harbor, registry:2) and through
// GitHub's API for GHCR, which doesn't. A registry that refuses (ECR) is
// left to its own rule for untagged images, which keep tags make safe.

// teamGrace is how long a replaced team build stays: every cluster gets
// many passes to keep what it still runs.
const teamGrace = 24 * time.Hour

// tagDigest returns the digest repo:tag points at in t, or "" when there's
// none.
func tagDigest(ctx context.Context, t target, repo, tag string) (string, error) {
	r, err := t.parse(repo + ":" + tag)
	if err != nil {
		return "", err
	}
	ropts, err := t.remote(ctx)
	if err != nil {
		return "", err
	}
	d, err := remote.Head(r, ropts...)
	if isGone(err) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return d.Digest.String(), nil
}

// noteReplaced records prev as replaced in repo, if the push of tag to a
// team registry put a different build there.
func (e *Engine) noteReplaced(ctx context.Context, t target, prefix, tag, prev string) error {
	if prefix == "" {
		return nil
	}
	repo, ref := builtRepo(tag)
	full := t.push + "/" + repo
	if err := e.replaced.addPushed(pushedBuild{Prefix: prefix, Repo: full, Tag: tag}); err != nil {
		return err
	}
	if prev == "" {
		return nil
	}
	now, err := tagDigest(ctx, t, full, ref)
	if err != nil || now == prev {
		return err
	}
	return e.replaced.add(replacedBuild{Prefix: prefix, Repo: full, Digest: prev, At: time.Now()})
}

// pruneTeam keeps what this cluster runs from team registries, lets go
// of what it no longer runs (releaseKeeps), then deletes the replaced
// builds whose time has come.
func (e *Engine) pruneTeam(ctx context.Context, used map[string]map[string]bool, push map[string]string) error {
	var errs []error
	for prefix, auth := range push {
		t, _ := e.build.targetOf(prefix, auth)
		dir := t.push + "/displacer/"
		for repo, digests := range used {
			if !strings.HasPrefix(repo, dir) {
				continue
			}
			for d := range digests {
				if err := e.keepTagged(ctx, t, prefix, repo, d); err != nil {
					errs = append(errs, fmt.Errorf("keeping %s@%s: %w", repo, d, err))
				}
			}
		}
	}
	errs = append(errs, e.releaseKeeps(ctx, used, push))
	return errors.Join(append(errs, e.deleteReplaced(ctx, push))...)
}

// keepTagged tags repo@digest with this cluster's keep tag unless :dev
// or that tag already points at it, and books repo as one to release
// keep tags in. A digest that's gone already has nothing left to keep.
func (e *Engine) keepTagged(ctx context.Context, t target, prefix, repo, digest string) error {
	if err := e.replaced.addKept(keptRepo{Prefix: prefix, Repo: repo}); err != nil {
		return err
	}
	keep := e.keepTag(digest)
	for _, tag := range []string{"dev", keep} {
		d, err := tagDigest(ctx, t, repo, tag)
		if err != nil {
			return err
		}
		if d == digest {
			return nil
		}
	}
	r, err := t.parse(repo + "@" + digest)
	if err != nil {
		return err
	}
	ropts, err := t.remote(ctx)
	if err != nil {
		return err
	}
	desc, err := remote.Get(r, ropts...)
	if isGone(err) {
		return nil
	} else if err != nil {
		return err
	}
	return remote.Tag(r.Context().Tag(keep), desc, ropts...)
}

// deleteReplaced deletes the replaced builds past teamGrace that nothing
// points at, and forgets the ones done with. A build whose login is gone
// for now waits.
func (e *Engine) deleteReplaced(ctx context.Context, push map[string]string) error {
	b := &e.replaced
	b.mu.Lock()
	b.load()
	todo := append([]replacedBuild(nil), b.builds...)
	b.mu.Unlock()

	var errs []error
	done := map[replacedBuild]bool{}
	for _, r := range todo {
		auth, ok := push[r.Prefix]
		if !ok || time.Since(r.At) < teamGrace {
			continue
		}
		t, _ := e.build.targetOf(r.Prefix, auth)
		finished, err := e.deleteIfUnkept(ctx, t, r)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s@%s: %w", r.Repo, r.Digest, err))
		}
		if finished {
			done[r] = true
		}
	}
	if len(done) > 0 {
		b.mu.Lock()
		kept := b.builds[:0]
		for _, r := range b.builds {
			if !done[r] {
				kept = append(kept, r)
			}
		}
		b.builds = kept
		if err := b.save(); err != nil {
			errs = append(errs, err)
		}
		b.mu.Unlock()
	}
	return errors.Join(errs...)
}

// deleteIfUnkept deletes r unless a tag points at it, and says whether
// r is finished with (deleted, current again, gone, or not deletable
// here). A build :dev points at again is no longer a replaced one. One a
// keep tag holds stays booked, to try again once its cluster lets go.
func (e *Engine) deleteIfUnkept(ctx context.Context, t target, r replacedBuild) (bool, error) {
	current, kept, err := heldBy(ctx, t, r.Repo, r.Digest)
	switch {
	case err != nil:
		return false, err
	case current:
		return true, nil
	case kept:
		return false, nil
	}
	err = e.deleteBuild(ctx, t, r.Repo, r.Digest)
	if errors.Is(err, errNoDelete) {
		return true, e.warnOnce(t.registryHost(), err)
	}
	return err == nil, err
}

// errNoDelete is a registry that won't delete through any API displacer
// speaks.
var errNoDelete = errors.New("doesn't take deletes")

// deleteBuild deletes repo@digest: through GitHub's API on GHCR, else
// the registry API. Gone already counts as deleted.
func (e *Engine) deleteBuild(ctx context.Context, t target, repo, digest string) error {
	if t.registryHost() == "ghcr.io" {
		return e.ghcrDelete(ctx, t, repo, digest)
	}
	r, err := t.parse(repo + "@" + digest)
	if err != nil {
		return err
	}
	ropts, err := t.remote(ctx)
	if err != nil {
		return err
	}
	err = remote.Delete(r, ropts...)
	var te *transport.Error
	switch {
	case err == nil, isGone(err):
		return nil
	case errors.As(err, &te) && (te.StatusCode == 405 || hasCode(te, transport.UnsupportedErrorCode)):
		return fmt.Errorf("%s %w through the registry API", t.registryHost(), errNoDelete)
	}
	return err
}

// hasCode reports whether te carries code among its registry errors.
func hasCode(te *transport.Error, code transport.ErrorCode) bool {
	for _, d := range te.Errors {
		if d.Code == code {
			return true
		}
	}
	return false
}

// warnOnce returns err the first time host refuses deletes, with what to
// do instead, for the node to log. Later passes stay quiet.
func (e *Engine) warnOnce(host string, err error) error {
	b := &e.replaced
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.warned == nil {
		b.warned = map[string]bool{}
	}
	if b.warned[host] {
		return nil
	}
	b.warned[host] = true
	return fmt.Errorf("%w: set the registry's own rule to expire untagged images (keep- tags protect what clusters run)", err)
}
