package instance

import (
	"fmt"
	"path/filepath"
	"strings"

	"displacer.sh/displacer/internal/compose"
)

// BaseName is the instance name of a project's base.
const BaseName = "base"

// Identity says which project and instance a compose file runs as.
type Identity struct {
	Project  string // the base's project name, shared by all its instances
	Instance string // "" for the base, else the overlay's name
	File     string // this compose file
	BaseFile string // the base's compose file (equal to File for the base)
	Branch   string // git branch, if any
}

// IsOverlay reports whether this is an overlay rather than a base.
func (id Identity) IsOverlay() bool { return id.Instance != "" }

// ID is the runtime name of the instance: the project name for a base,
// "<project>.<instance>" for an overlay. Project and instance names never
// contain a dot, so IDs can't collide.
func (id Identity) ID() string { return ID(id.Project, id.Instance) }

// ID is the runtime name of the instance named instance of project: the
// project name for the base (instance ""), "<project>.<instance>" for an
// overlay.
func ID(project, instance string) string {
	if instance == "" {
		return project
	}
	return project + "." + instance
}

// Name returns the instance name to show ("base" for a base).
func (id Identity) Name() string {
	if id.Instance == "" {
		return BaseName
	}
	return id.Instance
}

// Resolve loads a compose file and works out its identity. A file outside
// git, or in a repository's main worktree, is a base. A file in a linked
// worktree is an overlay of the same path in the main worktree, and the
// returned project is renamed to the base's project name.
func Resolve(file string) (Identity, *compose.Project, error) {
	if r, err := filepath.EvalSymlinks(file); err == nil {
		file = r
	}
	proj, err := compose.Load(file)
	if err != nil {
		return Identity{}, nil, err
	}
	id := Identity{Project: proj.Name, File: proj.File, BaseFile: proj.File}
	g, err := gitInfo(proj.Dir)
	if err != nil {
		return id, proj, nil
	}
	id.Branch = g.branch
	if g.gitDir == g.commonDir {
		return id, proj, nil
	}
	if filepath.Base(g.commonDir) != ".git" {
		return Identity{}, nil, fmt.Errorf("%s is a worktree of a bare repository, which has no base checkout", g.top)
	}
	main := filepath.Dir(g.commonDir)
	rel, err := filepath.Rel(g.top, proj.File)
	if err != nil || strings.HasPrefix(rel, "..") {
		return Identity{}, nil, fmt.Errorf("%s is outside its worktree %s", proj.File, g.top)
	}
	id.BaseFile = filepath.Join(main, rel)
	base, err := compose.Load(id.BaseFile)
	if err != nil {
		return Identity{}, nil, fmt.Errorf("this is a worktree of %s, but its base compose file can't be loaded: %w", main, err)
	}
	id.Project = base.Name
	proj.Name = base.Name
	id.Instance = overlayName(g.branch, g.top)
	return id, proj, nil
}

// overlayName is the instance name of the linked worktree at top on
// branch. With HEAD detached (branch "") it's named after the worktree's
// directory. A name that sanitizes to nothing or to "base" becomes "wt-"
// and the directory's name.
func overlayName(branch, top string) string {
	name := branch
	if name == "" {
		name = filepath.Base(top)
	}
	inst := Sanitize(name)
	if inst == "" || inst == BaseName {
		inst = "wt-" + Sanitize(filepath.Base(top))
	}
	return inst
}

// Sanitize turns a branch name into an instance name: lowercase letters,
// digits and dashes, at most 40 characters.
func Sanitize(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if ok {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimRight(b.String(), "-")
	if len(out) > 40 {
		out = strings.TrimRight(out[:40], "-")
	}
	return out
}
