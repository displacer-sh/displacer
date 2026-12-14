package demo

import (
	"context"

	"displacer.sh/displacer/internal/agentsetup"
	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/daemon"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/trust"
)

// Settings and the team: the demo's settings, team acme in full and each
// project's coding agent files. [Backend] serves them to the app's
// handlers.

type (
	// envSource is a world's settings and its env file.
	envSource interface {
		WebEnv() (c config.Config, file map[string]string)
	}
	// teamDetailSource is a world's team in full.
	teamDetailSource interface {
		TeamDetail(ctx context.Context) daemon.TeamDetail
	}
	// agentSetupSource is a world's project's coding agent files.
	agentSetupSource interface {
		AgentSetup(project string) (agentsetup.Status, bool)
	}
)

var (
	_ envSource        = (*Daemon)(nil)
	_ teamDetailSource = (*Daemon)(nil)
	_ agentSetupSource = (*Daemon)(nil)
)

// WebEnv is the settings the demo runs with, and an env file that moved
// one of them: a change waiting for a restart. The settings load from a
// fixed environment rather than the process's, so the demo reads the same
// anywhere, and that environment always loads.
func (d *Daemon) WebEnv() (config.Config, map[string]string) {
	c, _ := config.Load(map[string]string{"DISPLACER_CONFIG_DIR": "/Users/riley/.config/displacer", "DISPLACER_NODE": localNode,
		"DOCKER_HOST": "unix:///Users/riley/.orbstack/run/docker.sock"})
	return c, map[string]string{"DISPLACER_CONFIG_DIR": "/Users/riley/.config/displacer", "DISPLACER_NODE": localNode,
		"DOCKER_HOST": "unix:///Users/riley/.orbstack/run/docker.sock", "DISPLACER_STATS_EVERY": "5s"}
}

// TeamDetail is team acme with five of its eleven people.
func (d *Daemon) TeamDetail(context.Context) daemon.TeamDetail {
	s := device.Summary{Team: "acme", Name: "acme", Person: "p-riley", Identity: "riley@acme.dev", Role: "member",
		Device: "dx_1a2b3c4d5e6f", People: 11, Machines: []string{"devbox", "edge-fra", "hetzner-1", "hetzner-2"}}
	person := func(id, name, role string, devices int) daemon.PersonView {
		return daemon.PersonView{Person: trust.Person{ID: id, Name: name, Identity: name + "@acme.dev", Role: role}, Devices: devices, Admin: role == "admin"}
	}
	return daemon.TeamDetail{Summary: s, InTeam: true, Control: "control.acme.dev:7444",
		People: []daemon.PersonView{person("p-riley", "riley", "member", 1), person("p-ana", "ana", "admin", 2),
			person("p-jun", "jun", "member", 1), person("p-sam", "sam", "member", 2), person("p-ines", "ines", "admin", 1)}}
}

// AgentSetup has every project set up but pantry, which lost its hook,
// and ledger, never set up.
func (d *Daemon) AgentSetup(project string) (agentsetup.Status, bool) {
	switch project {
	case "pantry":
		return agentsetup.Status{MCP: true, Notes: true}, true
	case "ledger":
		return agentsetup.Status{}, true
	}
	return agentsetup.Status{MCP: true, Hook: true, Notes: true}, true
}
