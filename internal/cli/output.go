package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"displacer.sh/displacer/internal/controller"
)

// printStatus prints a project's services as a table, then their hostnames
// and databases, what is advised, and any errors. It's best effort: when
// stdout is gone there's nothing useful to do about a failed write.
func printStatus(st controller.Status) {
	fmt.Printf("%s · nodes %s\n\n", statusTitle(st), nodeList(st.Nodes))
	overlay := st.Base != ""
	t := newTable("SERVICE", "PLACEMENT", "STATE", "PROXY", "ROUTES", "NOTE")
	if overlay {
		t = newTable("SERVICE", "FORKED", "PLACEMENT", "STATE", "PROXY", "ROUTES", "NOTE")
	}
	for _, s := range st.Services {
		state := s.State
		if s.Status != "" {
			state = s.Status
		}
		if s.Replicas > 1 {
			state += fmt.Sprintf(", %d/%d replicas ready", s.Ready, s.Replicas)
		}
		if s.Shared != "" {
			state = "shared (team " + s.Shared + ")"
			if s.State != "running" {
				state += ", " + s.State
			}
		}
		if s.Own {
			state = "own server, " + state
		}
		note := s.Busy
		if note == "" && s.Suggest != "" {
			note = "→ " + s.Suggest
		}
		if note == "" && s.Away != "" {
			note = "offline from " + s.Away + " (`displacer online` sends it back)"
		}
		if note == "" && s.NotHere {
			note = "image not on this machine yet (needed offline)"
		}
		if note == "" && s.Pinned {
			note = "pinned to base"
		}
		if note == "" && s.Source != "" {
			note = s.Source
		}
		if note == "" && s.BindMounts {
			note = "bind mounts (local only)"
		}
		routes := strings.Join(s.Published, ",")
		if !overlay {
			t.row(s.Service, s.Placement, state, s.Proxy, routes, note)
			continue
		}
		forked := "yes"
		if !s.Forked {
			forked, state, routes = "no", "base's ("+s.Node+")", "base's ports"
		}
		t.row(s.Service, forked, s.Placement, state, s.Proxy, routes, note)
	}
	_ = t.flush()
	printHostnames(st)
	printDatabases(st.Databases)
	printAdvice(st)
	for _, err := range st.Errors {
		fmt.Println("error:", err)
	}
}

// printAdvice lists what displacer advises, for `displacer sync` to do.
func printAdvice(st controller.Status) {
	if len(st.Advice) > 0 {
		fmt.Print("\nadvised:\n", controller.AdviceSummary(st.Advice))
	}
	switch {
	case st.Suggestions != nil:
		fmt.Println("\nrun `displacer sync` to run this worktree's code (→), or `displacer sync ID...` (--all) for the advice")
	case len(st.Advice) > 0:
		fmt.Println("\nrun `displacer sync ID...` (or --all) to do it")
	}
}

// printHostnames lists the HTTP hostnames: in an overlay the forked
// services' (the others are the base's, at the same name with the
// instance's own suffix), and the env file that carries them.
func printHostnames(st controller.Status) {
	overlay := st.Base != ""
	var lines []string
	for _, s := range st.Services {
		if s.URL != "" && (!overlay || s.Forked) {
			lines = append(lines, fmt.Sprintf("  %-12s %s", s.Service, s.URL))
		}
	}
	if len(lines) > 0 {
		fmt.Println("\nhttp:")
		fmt.Println(strings.Join(lines, "\n"))
	}
	if st.EnvFile != "" {
		fmt.Printf("\nenv file: %s\n", st.EnvFile)
	}
}

// printDatabases lists each database server's database for the instance.
func printDatabases(dbs []controller.DatabaseStatus) {
	if len(dbs) == 0 {
		return
	}
	fmt.Println()
	t := newTable("DATABASE", "SERVER", "MODE", "STATE", "USED BY")
	for _, d := range dbs {
		state := d.State
		if d.Base != "" && d.Name != d.Base {
			state += ", base's is " + d.Base
		}
		if d.Team != "" {
			state += ", team " + d.Team + "'s server as " + d.User
		}
		t.row(d.Name, d.Service+" ("+d.Engine+")", d.Mode, state, orDash(strings.Join(d.Users, ",")))
	}
	_ = t.flush()
}

// orDash is s, or "-" when it's empty, for a table's cell.
func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// statusTitle is the first line of a project's status: the project, the
// worktree and branch of an overlay, the team base, and any state but up.
func statusTitle(st controller.Status) string {
	title := "project " + st.Project
	if st.Base != "" {
		title += " · worktree overlay " + st.Instance
		if st.Branch != "" {
			title += " (branch " + st.Branch + ")"
		}
	}
	if st.TeamBase != "" {
		title += " · on " + st.TeamBase
	}
	if st.State != "" && st.State != controller.StateUp {
		title += " · " + st.State
	}
	return title
}

// nodeList is "laptop (this machine), devbox (direct), pg (DISCONNECTED)".
func nodeList(ns []controller.NodeStatus) string {
	if len(ns) == 0 {
		return "none"
	}
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = n.Name + " (" + linkState(n) + ")"
	}
	return strings.Join(parts, ", ")
}

// linkState is the link to a node in a word or two: this machine,
// connecting, DISCONNECTED, or its path (direct, relay, p2p) and what it
// goes through.
func linkState(n controller.NodeStatus) string {
	switch {
	case n.Local:
		return "this machine"
	case n.Connecting:
		return "connecting"
	case !n.Connected:
		return "DISCONNECTED"
	case n.Via != "":
		return n.Path + " via " + n.Via
	}
	return n.Path
}

// printNotes prints each note on a line of its own.
func printNotes(notes []string) {
	for _, n := range notes {
		fmt.Println("note:", n)
	}
}

// table writes rows to stdout in aligned columns. The first write error is
// kept and returned by flush.
type table struct {
	tw  *tabwriter.Writer
	err error
}

// newTable starts a table on stdout with header, if any, as its first row.
func newTable(header ...any) *table { return newTableTo(os.Stdout, header...) }

// newTableTo is newTable printing to w. With no header it starts with
// the first row.
func newTableTo(w io.Writer, header ...any) *table {
	t := &table{tw: tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)}
	if len(header) > 0 {
		t.row(header...)
	}
	return t
}

// row adds a row, each column formatted with fmt.Sprint.
func (t *table) row(cols ...any) {
	if t.err != nil {
		return
	}
	line := make([]string, len(cols))
	for i, c := range cols {
		line[i] = fmt.Sprint(c)
	}
	_, t.err = fmt.Fprintln(t.tw, strings.Join(line, "\t"))
}

// flush prints the aligned table, or returns the first write error.
func (t *table) flush() error {
	if t.err != nil {
		return t.err
	}
	return t.tw.Flush()
}
