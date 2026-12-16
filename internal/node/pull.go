package node

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/registry"
	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/wire"
)

// privateCheckTTL is how long a successful check of a private image
// stands for everyone resolving the same login.
const privateCheckTTL = 10 * time.Minute

// privateBook is the images pulled here with a login, by canonical ref.
type privateBook struct {
	mu      sync.Mutex
	loaded  bool
	images  map[string]time.Time // ref -> when pulled
	checked map[string]time.Time // scope + " " + ref -> last good check
}

// ensurePulled makes sure ref is here for the person behind ctx: it pulls
// it with their login if it is missing, and checks they may use it if it
// is here and private. It says whether it pulled. On an owned runtime, an
// image pulled anonymously is taken off the private list, since that pull
// shows it's public. The package doc's "Private registries" section says
// which login a pull uses.
func (r *Runtime) ensurePulled(ctx context.Context, ref string) (bool, error) {
	return r.pullAs(ctx, ref, pullHow{})
}

// pullHow is a service's pull_policy and platform.
type pullHow struct{ policy, platform string }

// pullAs is ensurePulled by a service's pull_policy and platform. Always
// pulls even when ref is here, as does a platform, since a ref that's here
// may be another platform's (a pull of what's current costs little). Never
// pulls nothing and refuses a ref that isn't here.
func (r *Runtime) pullAs(ctx context.Context, ref string, how pullHow) (bool, error) {
	present, err := r.HasImage(ctx, ref)
	if err != nil {
		return false, err
	}
	login := r.login(ctx, ref)
	force := how.policy == wire.PullAlways || how.platform != ""
	switch {
	case how.policy == wire.PullNever && !present:
		return false, fmt.Errorf("%s isn't on this machine, and its pull_policy is never", ref)
	case how.policy == wire.PullNever, present && !force:
		return false, r.mayUse(ctx, ref, login)
	}
	if err := r.Engine.PullImage(ctx, ref, login.Header(), how.platform); err != nil {
		if login.Source == "" {
			return false, err
		}
		return false, fmt.Errorf("pulling with the login from %s: %w", login.Source, err)
	}
	if r.opts.Owned {
		r.markPrivate(ref, !login.Anonymous())
	}
	return true, nil
}

// login is the login the person behind ctx pulls ref with here. Problems
// finding one are logged, and the pull goes on with the next source.
func (r *Runtime) login(ctx context.Context, ref string) registry.Login {
	if r.opts.TeamLogins != nil {
		all, err := r.opts.TeamLogins(ctx)
		if err != nil {
			r.opts.Log.Warn("team registry logins", "err", err)
		}
		for _, tl := range registry.Matching(all, ref) {
			if r.allow(ctx, policy.Run, "pull", "", "", tl.Env) == nil {
				return r.teamAuth(ctx, tl).Login
			}
		}
	}
	if r.opts.Registry != nil {
		l, err := r.opts.Registry(ref)
		if err != nil {
			r.opts.Log.Warn("registry login", "image", ref, "err", err)
		}
		if err == nil && !l.Anonymous() {
			return l
		}
	}
	return registry.Login{}
}

// teamAuth fills in an ECR login's password, got with this machine's own
// AWS credentials, only once a pull has picked it, so an ECR login never
// slows a pull it doesn't cover. A failure leaves the login without
// credentials and says why in its Source, which the pull's error names.
func (r *Runtime) teamAuth(ctx context.Context, tl registry.TeamLogin) registry.TeamLogin {
	out, err := r.ecr.Login(ctx, tl)
	if err != nil {
		r.opts.Log.Warn("no ECR password", "env", tl.Env, "err", err, "cause", errors.Unwrap(err))
		out.Login.Source += ", which got no ECR password: " + err.Error()
	}
	return out
}

// buildTarget is the team registry the person behind ctx pushes builds
// to, and its login: the first login marked --push that the policy lets
// them use here. None is the engine's own place.
func (r *Runtime) buildTarget(ctx context.Context) (prefix string, login registry.Login) {
	if r.opts.TeamLogins == nil {
		return "", registry.Login{}
	}
	all, err := r.opts.TeamLogins(ctx)
	if err != nil {
		r.opts.Log.Warn("team registry logins", "err", err)
	}
	for _, tl := range registry.Pushers(all) {
		if r.allow(ctx, policy.Run, "build", "", "", tl.Env) == nil {
			return tl.Prefix, r.teamAuth(ctx, tl).Login
		}
	}
	return "", registry.Login{}
}

// pushLogins is every team login that takes builds, by prefix: the agent
// prunes what it pushed there with them, whoever it pushed for.
func (r *Runtime) pushLogins(ctx context.Context) map[string]string {
	out := map[string]string{}
	if r.opts.TeamLogins == nil {
		return out
	}
	all, err := r.opts.TeamLogins(ctx)
	if err != nil {
		r.opts.Log.Warn("team registry logins", "err", err)
	}
	for _, tl := range registry.Pushers(all) {
		if _, ok := out[tl.Prefix]; !ok {
			out[tl.Prefix] = r.teamAuth(ctx, tl).Login.Header()
		}
	}
	return out
}

// checkNotBuilt refuses a compose image under a team registry's build
// directory: builds there are their owners', and run only as built. It
// matches by prefix too, for a name that won't parse as a reference. An
// error listing the logins is ignored here, since login logs it.
func (r *Runtime) checkNotBuilt(ctx context.Context, image string) error {
	if r.opts.TeamLogins == nil {
		return nil
	}
	all, _ := r.opts.TeamLogins(ctx)
	for _, tl := range registry.Pushers(all) {
		dir := registry.BuildDir(tl.Prefix)
		if registry.Covers(dir, image) || strings.HasPrefix(image, dir+"/") {
			return fmt.Errorf("%w: %s is one of displacer's builds, which run only as built", registry.ErrDenied, image)
		}
	}
	return nil
}

// mayUse checks that login reaches ref, if ref is a private image on a
// shared engine. A refusal reads like a failed pull, whether or not the
// image is here.
func (r *Runtime) mayUse(ctx context.Context, ref string, login registry.Login) error {
	if !r.opts.Owned || !r.isPrivate(ref) {
		return nil
	}
	key := login.Scope + " " + registry.CanonicalRef(ref)
	b := &r.private
	b.mu.Lock()
	ok := time.Since(b.checked[key]) < privateCheckTTL
	b.mu.Unlock()
	if ok {
		return nil
	}
	if err := login.Check(ctx, ref); err != nil {
		r.opts.Log.Info("private image refused", "image", ref, "err", err)
		return fmt.Errorf("%w for %s: %v", registry.ErrDenied, ref, err)
	}
	b.mu.Lock()
	if b.checked == nil {
		b.checked = map[string]time.Time{}
	}
	b.checked[key] = time.Now()
	b.mu.Unlock()
	return nil
}

// isPrivate reports whether ref was pulled here with a login.
func (r *Runtime) isPrivate(ref string) bool {
	b := &r.private
	b.mu.Lock()
	defer b.mu.Unlock()
	r.loadPrivate()
	_, ok := b.images[registry.CanonicalRef(ref)]
	return ok
}

// markPrivate lists ref as pulled with a login, or takes it off the list.
func (r *Runtime) markPrivate(ref string, private bool) {
	ref = registry.CanonicalRef(ref)
	b := &r.private
	b.mu.Lock()
	defer b.mu.Unlock()
	r.loadPrivate()
	if _, was := b.images[ref]; was == private {
		return
	}
	if private {
		b.images[ref] = time.Now()
	} else {
		delete(b.images, ref)
	}
	r.savePrivate()
}

// loadPrivate reads the list once. b.mu is held. A list that can't be
// read is logged and starts empty.
func (r *Runtime) loadPrivate() {
	b := &r.private
	if b.loaded {
		return
	}
	b.loaded, b.images = true, map[string]time.Time{}
	path := r.opts.PrivateImages
	if path == "" {
		return
	}
	var f privateFile
	_, err := privateFormat.Load(path, &f)
	if err == nil {
		b.images = f.Images
	}
	if err != nil {
		r.opts.Log.Warn("reading private images", "path", path, "err", err)
	}
	if b.images == nil {
		b.images = map[string]time.Time{}
	}
}

// privateFile is the private-images file. Format 1 was the bare map of
// image to time; format 2 holds it under "images" so it can carry a version.
type privateFile struct {
	Images map[string]time.Time `json:"images"`
}

// privateFormat versions the private-images file.
var privateFormat = statefile.Format{Current: 2, Steps: []statefile.Step{statefile.Wrap("images")}}

// savePrivate writes the list. b.mu is held.
func (r *Runtime) savePrivate() {
	path := r.opts.PrivateImages
	if path == "" {
		return
	}
	err := os.MkdirAll(filepath.Dir(path), 0o700)
	if err == nil {
		err = privateFormat.Save(path, privateFile{Images: r.private.images}, 0o600)
	}
	if err != nil {
		r.opts.Log.Warn("saving private images", "path", path, "err", err)
	}
}
