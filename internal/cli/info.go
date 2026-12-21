package cli

import (
	"context"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/wire"
)

// printInfo is `ps --all`: the daemon, the machines it links to and those
// still pending, and every running project and worktree overlay. A daemon
// in no team can't list pending machines, and has none.
func printInfo(ctx context.Context, cl *daemon.Client) error {
	in, err := cl.Info(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("daemon pid %d · node %s\n\n", in.PID, in.Node)
	agents := newTable("NODE", "ADDRESS", "LINK", "VERSION")
	for _, a := range in.Agents {
		link := linkState(controller.NodeStatus{Connected: a.Connected, Connecting: a.Connecting, Path: a.Path, Via: a.Via})
		if a.ManyPorts && a.Connected {
			link += " (many ports)"
		}
		agents.row(a.Name, a.Addr, link, versionCell(a.Build, a.Legacy, a.Compat))
	}
	pending, err := cl.PendingMachines(ctx)
	if err != nil {
		pending = nil
	}
	for _, p := range pending {
		agents.row(p.Name, "hub:"+p.Name, pendingCell(p), "-")
	}
	if err := agents.flush(); err != nil {
		return err
	}
	printPendingWhy(pending)
	printWhyDown(in.Agents)
	printWhyRelayed(in.Agents)
	printAddrWhy(in.Agents)
	printCompat(in.Agents)
	printReleases(in.Agents)
	fmt.Println()
	projects := newTable("ID", "INSTANCE", "BRANCH", "STATE", "REMOTE", "DIRECTORY")
	var waiting []daemon.ProjectInfo
	for _, p := range in.Projects {
		projects.row(p.Name, p.Instance, p.Branch, p.State, p.Remote, p.Dir)
		if p.State == "waiting" {
			waiting = append(waiting, p)
		}
	}
	if err := projects.flush(); err != nil {
		return err
	}
	for _, p := range waiting {
		fmt.Printf("\n%s is waiting: %s\n  it starts when its servers answer; `displacer offline` starts it here now\n", p.Name, p.Why)
	}
	return nil
}

// printWhyDown says, under the nodes table, why each node that is down is
// down and what fixes it.
func printWhyDown(agents []daemon.AgentInfo) {
	for _, a := range agents {
		if a.Connected || a.Why == "" {
			continue
		}
		fmt.Printf("\n%s is down: %s\n", a.Name, a.Why)
		if a.Fix != "" {
			fmt.Printf("  → %s\n", a.Fix)
		}
	}
}

// printWhyRelayed says, under the nodes table, why each relayed node isn't
// direct and what would let it be.
func printWhyRelayed(agents []daemon.AgentInfo) {
	for _, a := range agents {
		if a.RelayWhy == "" {
			continue
		}
		fmt.Printf("\n%s is relayed: %s\n", a.Name, a.RelayWhy)
		if a.RelayFix != "" {
			fmt.Printf("  → %s\n", a.RelayFix)
		}
	}
}

// printAddrWhy warns, under the nodes table, about each machine reached at
// an address it doesn't report, which can't be found again if it moves.
func printAddrWhy(agents []daemon.AgentInfo) {
	for _, a := range agents {
		if a.AddrWhy == "" {
			continue
		}
		fmt.Printf("\n%s: %s\n", a.Name, a.AddrWhy)
		if a.AddrFix != "" {
			fmt.Printf("  → %s\n", a.AddrFix)
		}
	}
}

// versionCell is a node's build for a table: the build, "legacy" for one
// from before versions, and how it fits when that isn't ok.
func versionCell(build string, legacy bool, c *wire.Compat) string {
	switch {
	case c == nil:
		return "-"
	case legacy:
		build = "legacy"
	case build == "":
		build = "?"
	}
	if c.State != wire.CompatOK {
		build += " (" + c.State + ")"
	}
	return build
}

// printReleases says, under the nodes table, which nodes' channels offer
// a newer release they'd take, and the command that installs it.
func printReleases(agents []daemon.AgentInfo) {
	for _, a := range agents {
		if line := releaseLine(a); line != "" {
			fmt.Printf("\n%s\n", line)
		}
	}
}

// releaseLine is a's newer release in words, or "" when it has none.
func releaseLine(a daemon.AgentInfo) string {
	r := a.Release
	if r == nil || !r.Newer || r.Offered == "" {
		return ""
	}
	name, cmd := a.Name, "displacer machine update "+a.Name
	if hub, ok := strings.CutSuffix(a.Name, " (hub)"); ok {
		name, cmd = "the hub "+hub, "displacer hub update"
	}
	return fmt.Sprintf("%s: displacer %s is available (`%s` installs it)", name, r.Offered, cmd)
}

// printCompat says, under the nodes table, how each node whose build
// doesn't match this machine's fits with it.
func printCompat(agents []daemon.AgentInfo) {
	for _, a := range agents {
		if a.Compat == nil || a.Compat.State == wire.CompatOK {
			continue
		}
		fmt.Printf("\n%s: %s\n", a.Name, a.Compat.Note)
	}
}
