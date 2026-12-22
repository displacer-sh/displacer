package mcp

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/controller"
)

// Brief is a few lines for a coding agent's context at the start of a
// session (`displacer mcp brief`, the hook agentsetup installs): where this
// checkout's services run, how to reach them, what is advised.
func Brief(st controller.Status) string {
	var b strings.Builder
	if st.Base != "" {
		fmt.Fprintf(&b, "displacer: this is worktree %s of project %s (branch %s); services it hasn't forked are the base's.\n",
			st.Instance, st.Project, st.Branch)
		fmt.Fprintf(&b, "  give every displacer_* call directory: %s, so it acts on this worktree and not the base\n", st.Dir)
	} else {
		fmt.Fprintf(&b, "displacer: project %s runs its compose services; don't start your own copies.\n", st.Project)
	}
	var here, there, forked []string
	for _, s := range st.Services {
		switch {
		case st.Base != "" && s.Forked:
			forked = append(forked, s.Service+" on "+s.Node)
		case st.Base != "":
		case s.Node == st.LocalNode:
			here = append(here, s.Service)
		default:
			there = append(there, s.Service+" on "+s.Node)
		}
	}
	line := func(label string, xs []string) {
		if len(xs) > 0 {
			fmt.Fprintf(&b, "  %s: %s\n", label, strings.Join(xs, ", "))
		}
	}
	line("on this machine", here)
	line("on servers", there)
	line("forked here", forked)
	for _, svc := range slices.Sorted(maps.Keys(st.Needs)) {
		fmt.Fprintf(&b, "  in use for %s: %s (displacer_done when finished)\n", st.Needs[svc].Intent, svc)
	}
	if st.EnvFile != "" {
		fmt.Fprintf(&b, "  addresses: source %s before a dev server or tests\n", st.EnvFile)
	}
	if len(st.Advice) > 0 {
		b.WriteString("Advised (displacer_apply with the IDs, or displacer sync ID... in a shell):\n")
		b.WriteString(controller.AdviceSummary(st.Advice))
	}
	b.WriteString("Before working on a service call displacer_need (edit, debug or loadtest); displacer_status has ports and URLs.\n")
	return b.String()
}
