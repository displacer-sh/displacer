package kube

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/google/go-containerregistry/pkg/v1/remote"
	bk "github.com/moby/buildkit/client"
	"github.com/moby/go-archive"
	"github.com/tonistiigi/fsutil"

	"displacer.sh/displacer/internal/engine"
)

// Builds: the kubelet pulls only from registries, so a built image goes
// to one. The agent unpacks a build context, BuildKit (a sidecar in the
// agent's pod) builds it for the cluster's own platform and pushes it,
// and a workload runs it by digest, so a rebuild under the same tag is
// never served stale from a node's cache.
//
// The registry is the team's when it has a login marked for pushes
// (engine.Build.Push): builds go under <prefix>/displacer/<owner>/ with
// that login, and pods pull them with it as a pull secret. Otherwise it's
// the engine's own, reached twice: BuildKit pushes to PushRegistry from
// inside the pod network, and nodes' container runtimes pull from
// PullRegistry, the same registry as a node sees it (the in-cluster one
// on a NodePort at localhost).

// buildOptions is where builds go.
type buildOptions struct {
	buildkit string // BuildKit's address; "" is no builds
	push     string // registry host as BuildKit and the agent reach it
	pull     string // the same registry as nodes reach it
	insecure bool   // plain HTTP to push
	// login is the own registry's login, set by EnsureRegistryLogin while
	// builds may read it. Copies of buildOptions share it.
	login *ownLogin
}

// ownLogin is the own registry's login, X-Registry-Auth; "" is none.
type ownLogin struct {
	mu   sync.RWMutex
	auth string
}

// auth is the own registry's login, or "" for none.
func (b buildOptions) auth() string {
	if b.login == nil {
		return ""
	}
	b.login.mu.RLock()
	defer b.login.mu.RUnlock()
	return b.login.auth
}

// setAuth sets the own registry's login. Make b with buildOptionsOf for
// this to be safe while builds read it.
func (b *buildOptions) setAuth(auth string) {
	if b.login == nil {
		b.login = &ownLogin{}
	}
	b.login.mu.Lock()
	defer b.login.mu.Unlock()
	b.login.auth = auth
}

// buildOptionsOf returns o's build settings. The pull registry defaults to
// the push registry.
func buildOptionsOf(o Options) buildOptions {
	b := buildOptions{buildkit: o.BuildKit, push: o.PushRegistry, pull: o.PullRegistry, insecure: o.InsecureRegistry,
		login: &ownLogin{}}
	if b.pull == "" {
		b.pull = b.push
	}
	return b
}

// target is where one build goes: a registry's push and pull names for
// the same repository root, and its login.
type target struct {
	push, pull string
	auth       string // X-Registry-Auth; "" is anonymous
	insecure   bool
	own        bool // the engine's own registry, not a team's
}

// targetOf returns the team registry prefix's target, or the engine's own
// when prefix is "".
func (b buildOptions) targetOf(prefix, auth string) (target, error) {
	if prefix != "" {
		return target{push: prefix, pull: prefix, auth: auth}, nil
	}
	if b.push == "" {
		return target{}, fmt.Errorf("building images: %w (no registry to push to: add a team login with `displacer registry add --push`, or set DISPLACER_K8S_PUSH_REGISTRY)", engine.ErrUnsupported)
	}
	return target{push: b.push, pull: b.pull, insecure: b.insecure, auth: b.auth(), own: true}, nil
}

// builtRepo returns where tag goes in the registry, under displacer/. Tags
// are owner/displacer-<instance>-<service>:dev, one repository each.
func builtRepo(tag string) (repo, ref string) {
	repo, ref = tag, "dev"
	if i := strings.LastIndex(tag, ":"); i > strings.LastIndex(tag, "/") {
		repo, ref = tag[:i], tag[i+1:]
	}
	return "displacer/" + strings.ToLower(repo), ref
}

// pushRef returns the reference BuildKit pushes tag to in t.
func (t target) pushRef(tag string) string {
	repo, ref := builtRepo(tag)
	return t.push + "/" + repo + ":" + ref
}

// ImageBuild builds b.Tag from a tar context with BuildKit and pushes it.
// Builds hold off pruning while they run. On a team registry it first
// reads the digest the tag held, if it can, so a build the push replaces
// is recorded for a later prune pass to delete.
func (e *Engine) ImageBuild(ctx context.Context, tarCtx io.Reader, b engine.Build) error {
	if e.build.buildkit == "" {
		return fmt.Errorf("building images: %w (no BuildKit set)", engine.ErrUnsupported)
	}
	t, err := e.build.targetOf(b.Push, b.PushAuth)
	if err != nil {
		return err
	}
	tag, dockerfile := b.Tag, b.Dockerfile
	dir, err := os.MkdirTemp("", "displacer-build-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := archive.Untar(tarCtx, dir, &archive.TarOptions{NoLchown: true}); err != nil {
		return fmt.Errorf("build context: %w", err)
	}
	fs, err := fsutil.NewFS(dir)
	if err != nil {
		return err
	}
	if dockerfile == "" {
		dockerfile = "Dockerfile"
	}
	c, err := bk.New(ctx, e.build.buildkit)
	if err != nil {
		return fmt.Errorf("buildkit: %w", err)
	}
	defer func() { _ = c.Close() }()
	attrs := map[string]string{"name": t.pushRef(tag), "push": "true"}
	if t.insecure {
		attrs["registry.insecure"] = "true"
	}
	session, err := pushSession(t)
	if err != nil {
		return err
	}
	unlock := e.buildLock()
	defer unlock()
	var prev string
	if b.Push != "" {
		repo, ref := builtRepo(tag)
		prev, _ = tagDigest(ctx, t, t.push+"/"+repo, ref)
	}
	_, err = c.Solve(ctx, nil, bk.SolveOpt{
		Frontend:      "dockerfile.v0",
		FrontendAttrs: frontendAttrs(dockerfile, b),
		LocalMounts:   map[string]fsutil.FS{"context": fs, "dockerfile": fs},
		Exports:       []bk.ExportEntry{{Type: bk.ExporterImage, Attrs: attrs}},
		Session:       session,
	}, nil)
	if err != nil {
		return fmt.Errorf("build %s: %w", tag, err)
	}
	e.noteBuilt(t, tag)
	if err := e.noteReplaced(ctx, t, b.Push, tag, prev); err != nil {
		return fmt.Errorf("recording the build %s replaced: %w", tag, err)
	}
	return nil
}

// builtImage returns what a workload runs for a built tag: the pull registry's
// name, pinned to the digest the push registry has for it now. prefix and
// auth are the team registry it was pushed to, as for ImageBuild.
func (e *Engine) builtImage(ctx context.Context, tag, prefix, auth string) (image, login string, err error) {
	if e.build.buildkit == "" {
		return "", "", fmt.Errorf("%s is built from source: %w", tag, engine.ErrUnsupported)
	}
	t, err := e.build.targetOf(prefix, auth)
	if err != nil {
		return "", "", err
	}
	r, err := t.parse(t.pushRef(tag))
	if err != nil {
		return "", "", err
	}
	opts, err := t.remote(ctx)
	if err != nil {
		return "", "", err
	}
	d, err := remote.Head(r, opts...)
	if err != nil {
		return "", "", fmt.Errorf("%s isn't in the registry (build it first): %w", tag, err)
	}
	repo, _ := builtRepo(tag)
	return t.pull + "/" + repo + "@" + d.Digest.String(), t.auth, nil
}

// frontendAttrs is the Dockerfile frontend's options for b: its file, and
// its args and target as BuildKit names them.
func frontendAttrs(dockerfile string, b engine.Build) map[string]string {
	attrs := map[string]string{"filename": dockerfile}
	for k, v := range b.Args {
		attrs["build-arg:"+k] = v
	}
	if b.Target != "" {
		attrs["target"] = b.Target
	}
	return attrs
}
