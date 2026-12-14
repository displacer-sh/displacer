package kube

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/go-containerregistry/pkg/v1/remote"
)

// ForgetBuilds deletes the builds match picks (a gone instance's): from
// the own registry, and from each team registry this agent pushed them
// to. What a workload here runs stays, and so does a team build any
// cluster keeps (a keep- tag). It says which tags went.
func (e *Engine) ForgetBuilds(ctx context.Context, match func(string) bool, push map[string]string) ([]string, error) {
	e.books.mu.Lock()
	defer e.books.mu.Unlock()
	used, err := e.pinnedInUse(ctx)
	if err != nil {
		return nil, err
	}
	removed, err := e.forgetOwn(ctx, match, used)
	errs := []error{err}

	b := &e.replaced
	b.mu.Lock()
	b.load()
	pushed := append([]pushedBuild(nil), b.pushed...)
	b.mu.Unlock()
	gone := map[string]bool{}
	for _, p := range pushed {
		auth, ok := push[p.Prefix]
		if !ok || !match(p.Tag) {
			continue
		}
		t, _ := e.build.targetOf(p.Prefix, auth)
		done, err := e.forgetTeamRepo(ctx, t, p.Repo, used[p.Repo])
		errs = append(errs, err)
		if done {
			gone[p.Repo] = true
			removed = append(removed, p.Tag)
		}
	}
	if len(gone) > 0 {
		b.mu.Lock()
		b.pushed = keepIf(b.pushed, func(p pushedBuild) bool { return !gone[p.Repo] })
		b.builds = keepIf(b.builds, func(r replacedBuild) bool { return !gone[r.Repo] })
		errs = append(errs, b.save())
		b.mu.Unlock()
	}
	return removed, errors.Join(errs...)
}

// forgetOwn deletes match's builds from the own registry; the next prune
// pass collects their layers.
func (e *Engine) forgetOwn(ctx context.Context, match func(string) bool, used map[string]map[string]bool) ([]string, error) {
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
	var removed []string
	var errs []error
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
			name := strings.TrimPrefix(repo, "displacer/") + ":" + tag
			if strings.HasPrefix(tag, keepPrefix) || !match(name) {
				continue
			}
			d, err := tagDigest(ctx, t, t.push+"/"+repo, tag)
			if err != nil || d == "" || used[e.build.pull+"/"+repo][d] {
				errs = append(errs, err)
				continue
			}
			if err := remote.Delete(r.Context().Digest(d), ropts...); err != nil && !isGone(err) {
				errs = append(errs, fmt.Errorf("%s: %w", name, err))
				continue
			}
			removed = append(removed, name)
		}
	}
	return removed, errors.Join(errs...)
}

// forgetTeamRepo deletes every build in a gone instance's team
// repository, unless a workload here runs one or a keep tag says a
// cluster does. Older builds the replaced record still holds go too. It
// says whether the repository is done with.
func (e *Engine) forgetTeamRepo(ctx context.Context, t target, repo string, used map[string]bool) (bool, error) {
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
		return true, nil
	} else if err != nil {
		return false, err
	}
	hold, err := placeholder()
	if err != nil {
		return false, err
	}
	digests := map[string]bool{}
	for _, tag := range tags {
		d, err := tagDigest(ctx, t, repo, tag)
		if err != nil {
			return false, err
		}
		if used[d] || (strings.HasPrefix(tag, keepPrefix) && d != hold && d != "") {
			return false, nil
		}
		if d != "" {
			digests[d] = true
		}
	}
	if t.registryHost() == "ghcr.io" {
		return true, e.ghcrDeletePackage(ctx, t, repo)
	}
	for _, rb := range e.replacedIn(repo) {
		digests[rb] = true
	}
	for d := range digests {
		err := e.deleteBuild(ctx, t, repo, d)
		if errors.Is(err, errNoDelete) {
			return true, e.warnOnce(t.registryHost(), err)
		} else if err != nil {
			return false, err
		}
	}
	return true, nil
}

// replacedIn returns the digests of the replaced builds recorded for repo.
func (e *Engine) replacedIn(repo string) []string {
	b := &e.replaced
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, r := range b.builds {
		if r.Repo == repo {
			out = append(out, r.Digest)
		}
	}
	return out
}

// keepIf filters xs in place to the elements keep accepts.
func keepIf[T any](xs []T, keep func(T) bool) []T {
	out := xs[:0]
	for _, x := range xs {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}
