package daemon

import (
	"os"
	"path/filepath"
	"sort"

	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/version"
)

// ProjectInfo is one line of the project list.
type ProjectInfo struct {
	Name     string `json:"name"` // the instance ID: "<project>" or "<project>.<instance>"
	Project  string `json:"project"`
	Instance string `json:"instance"` // "base" or the overlay's name
	Branch   string `json:"branch,omitempty"`
	Dir      string `json:"dir"`
	File     string `json:"file"`
	State    string `json:"state"`
	Why      string `json:"why,omitempty"`    // waiting: what for
	Remote   string `json:"remote,omitempty"` // the node "remote" means
}

// Info describes the daemon itself.
type Info struct {
	Node string `json:"node"`
	// Host is this computer's host mark key: apple on a Mac, else linux.
	Host string `json:"host,omitempty"`
	PID  int    `json:"pid"`
	// Version is the daemon's build (version.Version). The app restarts a
	// daemon it carries when an update leaves the two apart.
	Version  string        `json:"version,omitempty"`
	Agents   []AgentInfo   `json:"agents"`
	Projects []ProjectInfo `json:"projects"`
	// CodingAgents are the coding agents connected to the MCP server.
	CodingAgents []CodingAgent `json:"codingAgents,omitempty"`
}

// Info is the daemon's node, its machines and their links, its instances
// (each project's base before its worktrees) and the coding agents
// attached to it.
func (d *Daemon) Info() Info {
	in := Info{Node: d.nodeName, PID: os.Getpid(), Version: version.Version, Agents: d.agentInfo(), Projects: []ProjectInfo{}}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.projects {
		pi := ProjectInfo{Name: p.name, Dir: filepath.Dir(p.file), File: p.file, State: p.state, Why: p.why}
		pi.Project, pi.Instance = p.name, instance.BaseName
		if p.ctl != nil {
			pi.Remote = p.ctl.Remote()
			id := p.ctl.Identity()
			pi.Project, pi.Instance, pi.Branch = id.Project, id.Name(), id.Branch
		}
		in.Projects = append(in.Projects, pi)
	}
	sort.Slice(in.Agents, func(i, j int) bool { return in.Agents[i].Name < in.Agents[j].Name })
	sort.Slice(in.Projects, func(i, j int) bool {
		a, b := in.Projects[i], in.Projects[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if (a.Instance == instance.BaseName) != (b.Instance == instance.BaseName) {
			return a.Instance == instance.BaseName
		}
		return a.Name < b.Name
	})
	in.CodingAgents = d.codingAgents(in.Projects)
	return in
}
