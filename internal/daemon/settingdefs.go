package daemon

import (
	"strings"

	"displacer.sh/displacer/internal/config"
)

// settingDef is how Settings labels and draws a variable.
type settingDef struct {
	env, label, desc, section, group, kind, unit string
	options                                      []string
}

// settingDefs are the variables the daemon reads that Settings shows, in
// the order it shows them. The agent's and the hub's are left out: this
// daemon doesn't use them.
//
// A setting here must not be able to leave the app with no daemon to fix
// it from. So DISPLACER_CONFIG_DIR is left out: it holds the socket the
// app finds the daemon by, and all its state. A DOCKER_HOST is tried
// before it is saved, and a node name a team machine has is refused
// (WriteSettings). A new node name is safe: the daemon remembers the name
// it ran as and takes over what it made under the old one at its next
// start (nodename.go). The team knows this machine by its certificate.
var settingDefs = []settingDef{
	{env: "DISPLACER_NODE", label: "Node name", desc: "Empty uses the name saved when you joined a hub. A new name applies at the next start, and this computer's services start again under it.", section: "general", group: "This computer", kind: "text"},
	{env: "DISPLACER_CONNECT_TIMEOUT", label: "Connect timeout", desc: "How long to wait for a server when starting a project.", section: "machines", group: "Connections", kind: "short"},
	{env: "DISPLACER_STATS_EVERY", label: "Sample machines every", section: "machines", group: "Connections", kind: "short"},
	{env: "DISPLACER_MEMORY_PRESSURE", label: "Advise moves above", section: "projects", group: "Placement", kind: "short", unit: "% memory"},
	{env: "DISPLACER_AUTO_MOVE", label: "Make advised moves", section: "projects", group: "Placement", kind: "switch"},
	{env: "DISPLACER_DISCOVER_EVERY", label: "Look for worktrees every", section: "projects", group: "Placement", kind: "short"},
	{env: "DISPLACER_DB_TEMPLATE_MAX_AGE", label: "Reuse a database snapshot for", desc: "How old a snapshot can be before a new worktree's database copy needs a fresh one.", section: "projects", group: "Placement", kind: "short"},
	{env: "DISPLACER_ROUTER_LISTEN", label: "Host router", desc: "Where <service>.<instance>.<project>.localhost is served. Off serves nothing.", section: "network", group: "Listen", kind: "listen"},
	{env: "DOCKER_HOST", label: "Socket", desc: "Empty tries OrbStack, Docker Desktop, Colima, then /var/run/docker.sock.", section: "network", group: "Docker", kind: "long"},
	{env: "DISPLACER_PROXY_IMAGE", label: "Proxy image", desc: "Must include sh and socat.", section: "network", group: "Docker", kind: "long"},
	{env: "DISPLACER_READY_TIMEOUT", label: "Ready timeout", desc: "How long a container has to become healthy.", section: "network", group: "Docker", kind: "short"},
	{env: "DISPLACER_LOG_LEVEL", label: "Level", section: "advanced", group: "Logging", kind: "select", options: []string{"DEBUG", "INFO", "WARN", "ERROR"}},
	{env: "DISPLACER_LOG_FORMAT", label: "Format", section: "advanced", group: "Logging", kind: "segmented", options: []string{"text", "json"}},
	{env: "DISPLACER_EVENTS_MAX_AGE", label: "Keep for", section: "advanced", group: "Events", kind: "short"},
	{env: "DISPLACER_EVENTS_MAX_SIZE", label: "Up to", section: "advanced", group: "Events", kind: "short"},
	{env: "DISPLACER_EVENTS_STDOUT", label: "Also print to stdout", section: "advanced", group: "Events", kind: "switch"},
}

// secretVar says a variable holds a secret, which comes back masked.
func secretVar(name string) bool {
	return strings.HasSuffix(name, "_TOKEN") || strings.HasSuffix(name, "_PASSWORD") || strings.HasSuffix(name, "_SECRET")
}

// mask stands for a secret's value.
const mask = "••••••••"

// maskIf is mask for a value that is set, and "" for one that isn't.
func maskIf(v string) string {
	if v == "" {
		return ""
	}
	return mask
}

// varMap is vs by name.
func varMap(vs []config.Var) map[string]string {
	m := make(map[string]string, len(vs))
	for _, v := range vs {
		m[v.Name] = v.Value
	}
	return m
}
