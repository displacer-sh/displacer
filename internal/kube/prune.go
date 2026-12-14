package kube

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Pruning the engine's own registry (the one inside the cluster). Each
// built service has one repository and one tag (:dev), so a rebuild
// leaves the last build untagged and a removed instance leaves its
// repository behind. A prune pass, with no build running:
//
//  1. finds the digests every workload runs, sleeping ones included;
//  2. tags any of those a rebuild left untagged (keep-<digest>), so the
//     collector can't take an image a workload still wakes into;
//  3. deletes every manifest no workload runs, except in repositories
//     built in the last buildGrace (a build whose workload is still
//     being made);
//  4. runs the registry's garbage collector in its pod, which removes
//     untagged manifests and every blob nothing refers to.
//
// The registry must allow deletes and keep no blob cache (as in
// deploy/kubernetes/agent.yaml): a cache would remember collected blobs
// and let a later push skip them. A team registry isn't pruned: its builds are overwritten
// under the same tag, and its own retention rules take the rest.

const (
	buildGrace     = time.Hour
	roleRegistry   = "registry" // on the in-cluster registry's pod
	registryConfig = "/etc/docker/registry/config.yml"
	registryRoot   = "/var/lib/registry" // its rootdirectory in that config
	keepPrefix     = "keep-"
)

// buildBook keeps builds and pruning apart, and when each repository was
// last built.
type buildBook struct {
	mu      *sync.RWMutex // builds hold it shared; a prune alone
	at      *sync.Mutex
	started time.Time
	built   map[string]time.Time // repository -> last push, own registry
}

// newBuildBook returns a buildBook that counts every repository as built
// now.
func newBuildBook() buildBook {
	return buildBook{mu: &sync.RWMutex{}, at: &sync.Mutex{}, started: time.Now(), built: map[string]time.Time{}}
}

// buildLock holds off pruning for one build.
func (e *Engine) buildLock() func() {
	e.books.mu.RLock()
	return e.books.mu.RUnlock
}

// noteBuilt books tag as just pushed, when it went to the own registry.
func (e *Engine) noteBuilt(t target, tag string) {
	if !t.own {
		return
	}
	repo, _ := builtRepo(tag)
	e.books.at.Lock()
	e.books.built[repo] = time.Now()
	e.books.at.Unlock()
}

// recent reports whether repo was built within buildGrace, counting
// everything as built when the engine started: a build just before a
// restart may not have its workload yet.
func (e *Engine) recent(repo string, now time.Time) bool {
	e.books.at.Lock()
	defer e.books.at.Unlock()
	last := e.books.built[repo]
	if last.Before(e.books.started) {
		last = e.books.started
	}
	return now.Sub(last) < buildGrace
}

// PruneBuilds runs one prune pass: over the own registry, and over the
// team registries in push (prefix -> login).
func (e *Engine) PruneBuilds(ctx context.Context, push map[string]string) error {
	e.books.mu.Lock()
	defer e.books.mu.Unlock()
	used, err := e.pinnedInUse(ctx)
	if err != nil {
		return err
	}
	return errors.Join(e.pruneOwn(ctx, used), e.pruneTeam(ctx, used, push))
}

// pruneOwn is the pass over the own registry.
func (e *Engine) pruneOwn(ctx context.Context, used map[string]map[string]bool) error {
	if e.build.push == "" {
		return nil
	}
	t, _ := e.build.targetOf("", "")
	repos, err := e.ownRepos(ctx, t)
	if err != nil {
		return err
	}
	var errs []error
	now := time.Now()
	for _, repo := range repos {
		if err := e.pruneRepo(ctx, t, repo, used[e.build.pull+"/"+repo], !e.recent(repo, now)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", repo, err))
		}
	}
	if err := e.collectGarbage(ctx); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// pinnedInUse returns, by image name, the digests displacer's workloads run
// pinned, whether they're running or asleep: builds, in the own registry
// (under PullRegistry) or a team's.
func (e *Engine) pinnedInUse(ctx context.Context) (map[string]map[string]bool, error) {
	sel := metav1.ListOptions{LabelSelector: labelWorkload}
	deps, err := e.cs.AppsV1().Deployments("").List(ctx, sel)
	if err != nil {
		return nil, err
	}
	jobs, err := e.cs.BatchV1().Jobs("").List(ctx, sel)
	if err != nil {
		return nil, err
	}
	var specs []corev1.PodSpec
	for _, d := range deps.Items {
		specs = append(specs, d.Spec.Template.Spec)
	}
	for _, j := range jobs.Items {
		specs = append(specs, j.Spec.Template.Spec)
	}
	used := map[string]map[string]bool{}
	for _, s := range specs {
		for _, c := range s.Containers {
			repo, digest, pinned := strings.Cut(c.Image, "@")
			if !pinned {
				continue
			}
			if used[repo] == nil {
				used[repo] = map[string]bool{}
			}
			used[repo][digest] = true
		}
	}
	return used, nil
}

// ownRepos returns the repositories displacer's builds use in t.
func (e *Engine) ownRepos(ctx context.Context, t target) ([]string, error) {
	opts := []name.Option{}
	if t.insecure {
		opts = append(opts, name.Insecure)
	}
	reg, err := name.NewRegistry(t.push, opts...)
	if err != nil {
		return nil, err
	}
	ropts, err := t.remote(ctx)
	if err != nil {
		return nil, err
	}
	all, err := remote.Catalog(ctx, reg, ropts...)
	if err != nil {
		return nil, fmt.Errorf("listing the build registry: %w", err)
	}
	var out []string
	for _, r := range all {
		if strings.HasPrefix(r, "displacer/") {
			out = append(out, r)
		}
	}
	return out, nil
}

// pruneRepo keeps the digests in used tagged and, if del, deletes every
// other manifest in repo. A digest in used that's already collected has
// nothing to keep.
func (e *Engine) pruneRepo(ctx context.Context, t target, repo string, used map[string]bool, del bool) error {
	r, err := t.parse(t.push + "/" + repo)
	if err != nil {
		return err
	}
	rr := r.Context()
	ropts, err := t.remote(ctx)
	if err != nil {
		return err
	}
	tagged, err := digestsOf(rr, ropts)
	if err != nil {
		return err
	}
	for d := range used {
		if tagged[d] {
			continue
		}
		desc, err := remote.Get(rr.Digest(d), ropts...)
		if isGone(err) {
			continue
		} else if err != nil {
			return err
		}
		if err := remote.Tag(rr.Tag(keepPrefix+shortDigest(d)), desc, ropts...); err != nil {
			return err
		}
	}
	if !del {
		return nil
	}
	for d := range tagged {
		if used[d] {
			continue
		}
		if err := remote.Delete(rr.Digest(d), ropts...); err != nil && !isGone(err) {
			return err
		}
	}
	return nil
}

// digestsOf returns the digests repo's tags point at.
func digestsOf(repo name.Repository, ropts []remote.Option) (map[string]bool, error) {
	tags, err := remote.List(repo, ropts...)
	if isGone(err) {
		return map[string]bool{}, nil
	} else if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, tag := range tags {
		d, err := remote.Head(repo.Tag(tag), ropts...)
		if isGone(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		out[d.Digest.String()] = true
	}
	return out, nil
}

// collectGarbage runs the registry's collector in its pod, if the own
// registry is the one in the cluster.
func (e *Engine) collectGarbage(ctx context.Context) error {
	pods, err := e.cs.CoreV1().Pods("").List(ctx, metav1.ListOptions{LabelSelector: labelRole + "=" + roleRegistry})
	if err != nil {
		return err
	}
	for _, p := range pods.Items {
		if p.Status.Phase != corev1.PodRunning || p.DeletionTimestamp != nil {
			continue
		}
		var out bytes.Buffer
		// A registry nothing was ever pushed to has no repositories, which
		// the collector calls a failure.
		cmd := []string{"sh", "-c", "[ -d " + registryRoot + "/docker/registry/v2/repositories ] || exit 0; " +
			"exec registry garbage-collect --delete-untagged " + registryConfig}
		if err := e.execIn(ctx, p.Namespace, p.Name, "registry", cmd, nil, &out, &out); err != nil {
			return fmt.Errorf("registry garbage-collect: %w: %s", err, lastLine(out.String()))
		}
		return nil
	}
	return nil
}

// isGone reports a registry's "no such repository or manifest".
func isGone(err error) bool {
	var te *transport.Error
	return errors.As(err, &te) && te.StatusCode == 404
}

// shortDigest returns the first 12 hex digits of digest d, without its
// algorithm.
func shortDigest(d string) string {
	_, hex, _ := strings.Cut(d, ":")
	if len(hex) > 12 {
		hex = hex[:12]
	}
	return hex
}

// lastLine returns the end of a command's output, for an error.
func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "no output"
	}
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return s[i+1:]
	}
	return s
}
