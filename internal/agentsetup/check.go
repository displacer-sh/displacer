package agentsetup

import (
	"os"
	"path/filepath"
)

// Status is which of the files coding agents need a repository has as
// Apply would write them, for the agents it already uses (Detect).
type Status struct {
	MCP   bool // each agent's MCP config has the displacer server
	Hook  bool // each agent's session-start hook is there
	Notes bool // AGENTS.md (and the agents' other instructions) has displacer's section
	// Other is the project directory, relative to the repository's top
	// ("." for the top), that its agents are set up for when that is
	// another project; setting this one up would move them off it.
	Other string
}

// Done reports whether nothing is missing.
func (s Status) Done() bool { return s.MCP && s.Hook && s.Notes }

// Check reads what the project in dir's repository has, writing nothing.
func Check(dir string) (Status, error) {
	root, dir := FindRoot(dir)
	ch, err := Apply(Options{Root: root, ProjectDir: dir, DryRun: true})
	if e, ok := IsOtherProject(err); ok {
		return Status{Other: e.Have}, nil
	}
	if err != nil {
		return Status{}, err
	}
	st := Status{MCP: true, Hook: true, Notes: true}
	for _, c := range ch {
		switch c.kind {
		case kindMCP:
			st.MCP = false
		case kindHook:
			st.Hook = false
		default:
			st.Notes = false
		}
	}
	return st, nil
}

// FindRoot returns the top of dir's git checkout (the nearest directory
// up with a .git, or dir when it isn't in one) and dir itself. Both have
// symlinks resolved, so the project is seen inside its repository.
func FindRoot(dir string) (root, project string) {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d, dir
		}
		up := filepath.Dir(d)
		if up == d {
			return dir, dir
		}
		d = up
	}
}
