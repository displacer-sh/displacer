package agentsetup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Options say where the repository is, where its compose project is and
// which agents to set up.
type Options struct {
	// Root is the repository's top: where agents start and read their config.
	Root string
	// ProjectDir is the compose project's directory, Root or inside it.
	ProjectDir string
	// Agents are the agents to set up; none means Detect(Root).
	Agents []Agent
	// DryRun reports what would change without writing.
	DryRun bool
	// Replace repoints agents set up for another of the repository's
	// projects; without it Apply returns an OtherProjectError and writes
	// nothing.
	Replace bool
}

// Change is one file written (or that would be).
type Change struct {
	Path string `json:"path"` // relative to Root, with slashes
	What string `json:"what"`
	kind kind
}

// Apply writes the files and reports which ones changed. A file already as
// it should be is left alone and not reported.
func Apply(o Options) ([]Change, error) {
	rel, err := filepath.Rel(o.Root, o.ProjectDir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil, fmt.Errorf("the project %s is not inside %s", o.ProjectDir, o.Root)
	}
	if err := checkPinned(o.Root, rel, o.Replace); err != nil {
		return nil, err
	}
	agents := o.Agents
	if len(agents) == 0 {
		agents = Detect(o.Root)
	}
	var out []Change
	for _, s := range plan(o.Root, agents, rel) {
		changed, err := run(o.Root, s, o.DryRun)
		if err != nil {
			return out, err
		}
		if changed {
			out = append(out, Change{Path: s.path, What: s.what, kind: s.kind})
		}
	}
	return out, nil
}

// plan is every agent's steps in [All]'s order, then the notes. A step two
// agents share, such as .mcp.json for Claude Code and Copilot, appears
// once.
func plan(root string, agents []Agent, rel string) []step {
	var steps []step
	seen := map[string]bool{}
	for _, a := range All {
		if !slices.Contains(agents, a) {
			continue
		}
		for _, s := range stepsFor(a, rel) {
			if k := s.path + "\x00" + s.what; !seen[k] {
				seen[k] = true
				steps = append(steps, s)
			}
		}
	}
	notes := []string{"AGENTS.md"}
	if _, err := os.Stat(filepath.Join(root, "CLAUDE.md")); err == nil && slices.Contains(agents, Claude) {
		notes = append(notes, "CLAUDE.md")
	}
	for _, n := range notes {
		steps = append(steps, step{n, whatNotes, kindNotes, func(b []byte) ([]byte, error) { return notesMD(b, rel), nil }})
	}
	return steps
}

// run applies one step to its file and reports whether that changed it.
// In a dry run it reports without writing.
func run(root string, s step, dry bool) (bool, error) {
	p := filepath.Join(root, filepath.FromSlash(s.path))
	old, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	nb, err := s.edit(old)
	if err != nil {
		return false, fmt.Errorf("%s: %w", s.path, err)
	}
	if bytes.Equal(old, nb) {
		return false, nil
	}
	if dry {
		return true, nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return true, err
	}
	return true, os.WriteFile(p, nb, 0o644)
}

// projectArgs is the --project flag for a compose project below the root.
func projectArgs(rel string) []string {
	if rel == "." {
		return nil
	}
	return []string{"--project", filepath.ToSlash(rel)}
}
