package daemon

import (
	"context"
	"time"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/wire"
)

// Each machine says what build it runs when its link comes up (the
// handshake's version). The daemon shows it, and how it fits with this
// machine's build, in /v1/info, `ps --all` and the MCP status. A machine
// from before versions sends nothing: it's probed once per session for
// what it can be shown to have (controller.ProbeLegacy).

// versionInfo fills a's build fields from its link, once it has connected.
func (d *Daemon) versionInfo(a *AgentInfo, name string, l mesh.LinkInfo) {
	if !l.Seen {
		return
	}
	a.Build, a.Proto, a.Features, a.Legacy = l.Version.Build, l.Version.Proto, l.Version.Features, l.Version.Legacy()
	if a.Legacy {
		a.Features = l.Shown
	}
	c := wire.Compare(d.nodeName, wire.This(), name, l.Version, l.Shown, l.Probed)
	a.Compat = &c
}

// nodeVersion is a node's build for controller.NodeStatus.
func nodeVersion(st *controller.NodeStatus, local string, l mesh.LinkInfo) {
	if !l.Seen {
		return
	}
	st.Build, st.Legacy = l.Version.Build, l.Version.Legacy()
	c := wire.Compare(local, wire.This(), st.Name, l.Version, l.Shown, l.Probed)
	st.Compat = &c
}

// probeAgent probes an agent from before versions once its link is up,
// so what it has shows before anything needs it.
func (d *Daemon) probeAgent(name string) {
	p, err := d.mesh.Peer(name)
	if err != nil || !p.Version.Legacy() {
		return
	}
	ctx, cancel := context.WithTimeout(d.ctx, 30*time.Second)
	defer cancel()
	if err := controller.ProbeLegacy(ctx, p); err != nil {
		d.log.Debug("probe agent from before versions", "agent", name, "err", err)
	}
}
