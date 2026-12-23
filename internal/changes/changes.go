// Package changes works out which services a git worktree has changed
// relative to its base checkout. It only reports: forking is up to whoever
// asks (a person, a coding agent, or `displacer sync` on their behalf).
//
// A service changed when a file it is built from differs from the merge
// base of the two checkouts (committed, staged, unstaged or untracked, as
// the build would see it after .dockerignore), or when its definition in
// the compose file differs from the base's.
package changes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/moby/patternmatcher"

	"displacer.sh/displacer/internal/compose"
)

// Report is what changed in a worktree.
type Report struct {
	// Inputs are the changed paths each service is built from, relative to
	// the worktree's top. A service whose definition changed has the compose
	// file among them.
	Inputs map[string][]string
	// Stat is how far the worktree has moved from the base.
	Stat   Stat
	prints map[string]string
}

// Changed lists the changed services, sorted.
func (r Report) Changed() []string {
	out := make([]string, 0, len(r.Inputs))
	for s := range r.Inputs {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// Reason is a short description of why svc changed, or "".
func (r Report) Reason(svc string) string {
	in := r.Inputs[svc]
	switch len(in) {
	case 0:
		return ""
	case 1:
		return in[0]
	}
	return fmt.Sprintf("%s and %d more", in[0], len(in)-1)
}

// Fingerprint identifies the content of svc's changed inputs when Detect
// ran (path, size and modification time). It changes when they are edited
// again, so a fork built earlier can be told apart from the code on disk.
// An unchanged service has the fingerprint of no inputs.
func (r Report) Fingerprint(svc string) string {
	if fp, ok := r.prints[svc]; ok {
		return fp
	}
	return fingerprint("", nil)
}

// fingerprint hashes each path's name, size and modification time, or
// that it's gone. Writes to a hash never fail, so their errors are
// dropped.
func fingerprint(top string, paths []string) string {
	h := sha256.New()
	for _, p := range paths {
		_, _ = fmt.Fprintf(h, "%s\x00", p)
		if fi, err := os.Stat(filepath.Join(top, p)); err == nil {
			_, _ = fmt.Fprintf(h, "%d\x00%d\x00", fi.Size(), fi.ModTime().UnixNano())
		} else {
			h.Write([]byte("gone\x00"))
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// Detect compares a worktree's project with its base's. Both are loaded
// compose projects; their directories are inside their git checkouts.
// A Detector does the same and remembers what only moves with a commit.
func Detect(ctx context.Context, wt, base *compose.Project) (Report, error) {
	var d Detector
	return d.Detect(ctx, wt, base)
}

// Detect compares a worktree's project with its base's, as the package's
// Detect does.
func (d *Detector) Detect(ctx context.Context, wt, base *compose.Project) (Report, error) {
	h, err := d.history(ctx, wt.Dir, base.Dir)
	if err != nil {
		return Report{}, err
	}
	paths, added, deleted, err := changedPaths(ctx, h.top, h.mb)
	if err != nil {
		return Report{}, err
	}
	r := Report{Inputs: map[string][]string{}, prints: map[string]string{}}
	r.Stat = Stat{Ahead: h.ahead, Files: len(paths), Added: added, Deleted: deleted,
		LastCommit: h.last, Touched: touched(h.top, paths, h.last)}
	for name, s := range wt.Services {
		in, err := buildInputs(h.top, s, paths)
		if err != nil {
			return Report{}, fmt.Errorf("%s: %w", name, err)
		}
		if b := base.Services[name]; b != nil && !sameDefinition(s, wt.Dir, b, base.Dir) {
			if rel, err := filepath.Rel(h.top, realpath(wt.File)); err == nil {
				in = append([]string{rel}, in...)
			}
		}
		if len(in) > 0 {
			r.Inputs[name] = in
			r.prints[name] = fingerprint(h.top, in)
		}
	}
	return r, nil
}

// changedPaths are the paths, relative to top, that differ from mb in the
// working tree (committed since, staged or not), plus untracked files that
// aren't ignored, and the lines added and removed in tracked files. A
// rename counts as its old path removed and its new one added.
func changedPaths(ctx context.Context, top, mb string) (paths []string, added, deleted int, err error) {
	diff, err := git(ctx, top, "diff", "--numstat", "-z", "--no-renames", mb)
	if err != nil {
		return nil, 0, 0, err
	}
	untracked, err := git(ctx, top, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, 0, 0, err
	}
	paths, added, deleted = numstat(diff)
	for p := range strings.SplitSeq(untracked, "\x00") {
		if p != "" {
			paths = append(paths, filepath.FromSlash(p))
		}
	}
	sort.Strings(paths)
	return paths, added, deleted, nil
}

// buildInputs are the changed paths a service's build sees: files its
// Dockerfile copies from the build context (dockerfile.go) that
// .dockerignore doesn't exclude, the Dockerfile and its ignore files.
// .git and .displacer at the top of the context never count. A service
// built from outside the repository has none, since git can't tell what
// changed there.
func buildInputs(top string, s *compose.Service, paths []string) ([]string, error) {
	if s.Build == nil {
		return nil, nil
	}
	ctxDir := realpath(s.Build.Context)
	ctxRel, err := filepath.Rel(top, ctxDir)
	if err != nil || strings.HasPrefix(ctxRel, "..") {
		return nil, nil
	}
	dockerfile := s.Build.Dockerfile
	if dockerfile == "" {
		dockerfile = "Dockerfile"
	}
	if !filepath.IsAbs(dockerfile) {
		dockerfile = filepath.Join(ctxDir, dockerfile)
	}
	dfRel, _ := filepath.Rel(top, realpath(dockerfile))
	excludes, err := compose.DockerIgnore(ctxDir, dockerfile)
	if err != nil {
		return nil, err
	}
	pm, err := patternmatcher.New(excludes)
	if err != nil {
		return nil, fmt.Errorf(".dockerignore in %s: %w", ctxDir, err)
	}
	src := copied(s.Build, ctxDir, dockerfile)
	var in []string
	for _, p := range paths {
		if p == dfRel || p == dfRel+".dockerignore" || p == filepath.Join(ctxRel, ".dockerignore") {
			in = append(in, p)
			continue
		}
		rel, err := filepath.Rel(ctxRel, p)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if first := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]; first == ".git" || first == ".displacer" {
			continue
		}
		if excluded, err := pm.MatchesOrParentMatches(filepath.ToSlash(rel)); err == nil && excluded {
			continue
		}
		if !src.has(filepath.ToSlash(rel)) {
			continue
		}
		in = append(in, p)
	}
	return in, nil
}

// sameDefinition compares two services as written, with paths taken
// relative to their projects (the checkouts live in different directories).
// A host path both mount, such as the Docker socket, is the same path
// wherever the checkouts are, though it's relative to each differently.
func sameDefinition(a *compose.Service, aDir string, b *compose.Service, bDir string) bool {
	na, nb := normalize(a, aDir), normalize(b, bDir)
	if len(a.Volumes) == len(b.Volumes) {
		for i := range a.Volumes {
			if a.Volumes[i].Bind && b.Volumes[i].Bind && a.Volumes[i].Source == b.Volumes[i].Source {
				na.Volumes[i].Source, nb.Volumes[i].Source = "", ""
			}
		}
	}
	return reflect.DeepEqual(na, nb)
}

// normalize is s with its build context, an absolute Dockerfile and bind
// mount sources made relative to dir.
func normalize(s *compose.Service, dir string) compose.Service {
	n := *s
	rel := func(p string) string {
		if r, err := filepath.Rel(dir, p); err == nil {
			return r
		}
		return p
	}
	if s.Build != nil {
		b := *s.Build
		b.Context = rel(b.Context)
		if filepath.IsAbs(b.Dockerfile) {
			b.Dockerfile = rel(b.Dockerfile)
		}
		n.Build = &b
	}
	n.Volumes = nil
	for _, v := range s.Volumes {
		if v.Bind {
			v.Source = rel(v.Source)
		}
		n.Volumes = append(n.Volumes, v)
	}
	return n
}

// git runs git in dir and returns its stdout. A failure carries git's own
// stderr when there is any. GIT_OPTIONAL_LOCKS=0 keeps these read-only
// queries from taking the index lock.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

// realpath is p with symlinks resolved, or p itself if that fails.
func realpath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// Callers are the services that depend on any of svcs, directly or through
// others (the reverse depends_on closure), not counting svcs themselves.
// Forking them too makes requests through the app's entry points reach the
// changed code.
func Callers(p *compose.Project, svcs []string) []string {
	seen := map[string]bool{}
	for _, s := range svcs {
		seen[s] = true
	}
	var out []string
	for changed := true; changed; {
		changed = false
		for _, name := range p.SortedNames() {
			if seen[name] {
				continue
			}
			for _, dep := range p.Services[name].DependsOn {
				if seen[dep] {
					seen[name], changed = true, true
					out = append(out, name)
					break
				}
			}
		}
	}
	sort.Strings(out)
	return out
}
