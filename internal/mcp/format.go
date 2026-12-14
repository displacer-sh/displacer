package mcp

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/wire"
)

// jsonText renders v as indented JSON for a tool's result. The values are
// the daemon's own result types, which always marshal.
func jsonText(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

// formatStatus is displacer_status's result: a readable header of nodes,
// the env file and HTTP URLs, the services as JSON, then databases, needs,
// advice and recent events.
func formatStatus(st controller.Status) string {
	var b strings.Builder
	if st.Base != "" {
		fmt.Fprintf(&b, "worktree overlay %s of project %s (branch %s); unforked services are the base's\n", st.Instance, st.Project, st.Branch)
	}
	fmt.Fprintf(&b, "project %s (%s)\nthis machine is node %s; \"remote\" means %s\nnodes in use:\n",
		st.Project, st.Dir, st.LocalNode, orNone(st.RemoteNode))
	for _, n := range st.Nodes {
		state := "DISCONNECTED"
		switch {
		case n.Local:
			state = "this machine"
		case n.Connected:
			state = "linked, " + n.Path
		}
		if n.Build != "" {
			state += ", displacer " + n.Build
		}
		if n.Compat != nil && n.Compat.State != wire.CompatOK {
			state += "; " + n.Compat.State + ": " + n.Compat.Note
		}
		fmt.Fprintf(&b, "  %s: %s\n", n.Name, state)
	}
	if st.EnvFile != "" {
		fmt.Fprintf(&b, "env file (this instance's URLs and ports): %s\n", st.EnvFile)
	}
	var urls []string
	for _, s := range st.Services {
		if s.URL != "" {
			urls = append(urls, fmt.Sprintf("  %s: %s", s.Service, s.URL))
		}
	}
	if len(urls) > 0 {
		fmt.Fprintf(&b, "http services:\n%s\n", strings.Join(urls, "\n"))
	}
	b.WriteString("\n")
	b.WriteString(jsonText(st.Services))
	for i, d := range st.Databases {
		if i == 0 {
			b.WriteString("\n\ndatabases (on the server's usual name and port; only the database name differs per worktree):\n")
		}
		fmt.Fprintf(&b, "  %s on %s (%s, mode %s): %s", d.Name, d.Service, d.Engine, d.Mode, d.State)
		if d.Base != "" && d.Name != d.Base {
			fmt.Fprintf(&b, "; the base uses %s", d.Base)
		}
		if len(d.Users) > 0 {
			fmt.Fprintf(&b, "; used by %s", strings.Join(d.Users, ", "))
		}
		b.WriteString("\n")
	}
	for _, svc := range slices.Sorted(maps.Keys(st.Needs)) {
		fmt.Fprintf(&b, "\nin use for %s: %s (displacer_done puts it back)", st.Needs[svc].Intent, svc)
	}
	if len(st.Advice) > 0 {
		b.WriteString("\n\nadvice (displacer_apply with these IDs):\n")
		b.WriteString(controller.AdviceSummary(st.Advice))
	}
	if n := len(st.Events); n > 0 {
		b.WriteString("\n\nrecent events:\n")
		for _, e := range st.Events[max(0, n-15):] {
			fmt.Fprintf(&b, "  %s %s\n", e.Time.Format("15:04:05"), e.Message)
		}
	}
	for _, e := range st.Errors {
		fmt.Fprintf(&b, "error: %s\n", e)
	}
	return b.String()
}

// orNone names the project's default server, or says there isn't one.
func orNone(s string) string {
	if s == "" {
		return "no node (the team has several machines and none was chosen)"
	}
	return s
}
