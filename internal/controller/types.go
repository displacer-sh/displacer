package controller

import (
	"net"
	"strconv"
	"time"
)

// Status is a project's full state, as the CLI, GUI and MCP server see it.
type Status struct {
	Project string `json:"project"`
	// State is the instance's lifecycle: "starting" while `up` brings it
	// up, "up", or "stopping" while `down` tears it down. While it is
	// starting or stopping, each service it touches says so in Busy.
	State    string `json:"state"`
	Instance string `json:"instance"` // "base" or the overlay's name
	ID       string `json:"id"`       // runtime name, used by the API
	Branch   string `json:"branch,omitempty"`
	Base     string `json:"base,omitempty"` // an overlay's base ID
	// TeamBase says whose base this runs on, when it is a team's: "team
	// acme's base on box (main @ 1a2b3c4)".
	TeamBase string `json:"teamBase,omitempty"`
	// Team is the same, for a page to show: the team's base this base (or
	// an overlay's base) runs on. OwnBase: the person chose their own base
	// (`displacer team own`), so Team is unset even if one exists.
	Team        *TeamBaseStatus `json:"team,omitempty"`
	OwnBase     bool            `json:"ownBase,omitempty"`
	Dir         string          `json:"dir"`
	ComposeFile string          `json:"composeFile"`
	LocalNode   string          `json:"localNode"`
	RemoteNode  string          `json:"remoteNode,omitempty"` // what "remote" means
	Nodes       []NodeStatus    `json:"nodes"`                // the nodes the instance uses
	Services    []ServiceStatus `json:"services"`
	// Suggestions (overlays): what `displacer sync` would do to run this
	// worktree's code. Worked out when status is asked for.
	Suggestions *Suggestions `json:"suggestions,omitempty"`
	// Git (overlays): how far the worktree has moved from the base.
	Git *GitStat `json:"git,omitempty"`
	// Advice is what displacer would change about where services run, with
	// reasons (advice.go); Needs the services someone is working on (need.go).
	Advice []AdviceItem    `json:"advice,omitempty"`
	Needs  map[string]Need `json:"needs,omitempty"`
	// Databases are the database servers' databases this instance uses
	// (x-displacer.database).
	Databases []DatabaseStatus `json:"databases,omitempty"`
	Events    []Event          `json:"events,omitempty"`
	Errors    []string         `json:"errors,omitempty"`
	// EnvFile is the instance's env file (see envfile.go).
	EnvFile string `json:"envFile,omitempty"`
	// DefaultsFile is the project's .displacer.yaml, if it has one.
	DefaultsFile string `json:"defaultsFile,omitempty"`
}

// ServiceStatus is one service in a Status: where it runs, its container,
// and how to reach it.
type ServiceStatus struct {
	Service   string   `json:"service"`
	Placement string   `json:"placement"` // the node it runs on
	Node      string   `json:"node"`      // same as Placement
	State     string   `json:"state"`     // real container state, "missing", or "base"
	Status    string   `json:"status,omitempty"`
	Image     string   `json:"image,omitempty"`
	Proxy     string   `json:"proxy"` // proxies on the instance's other nodes: "running", "-", or what's wrong
	Ports     []int    `json:"ports,omitempty"`
	Published []string `json:"published,omitempty"`
	Build     bool     `json:"build"`
	// From is a built service's Dockerfile base images, as BaseImages reads
	// them: what it is built from, for the UI's mark.
	From []string `json:"from,omitempty"`
	// Icon is the service's x-displacer.icon, if it sets one.
	Icon string `json:"icon,omitempty"`
	// BindMounts means its mounts tie it to this machine: host paths, or
	// a volume whose data is outside Docker (compose.Service.Tied).
	BindMounts bool `json:"bindMounts"`
	// Source is how the copy of its source stands on the node it runs on,
	// when it bind-mounts the project's source and runs off the laptop:
	// "source synced to mini", or why not. "" otherwise.
	Source    string   `json:"source,omitempty"`
	DependsOn []string `json:"dependsOn,omitempty"`
	Busy      string   `json:"busy,omitempty"`
	// Away is the server a service came home from (`displacer offline`), if it
	// did and hasn't gone back.
	Away string `json:"away,omitempty"`
	// NotHere: it runs on another node and this machine lacks its image,
	// so `displacer offline` would need the network for it. The daemon
	// pulls (or builds) it here in the background (warm.go).
	NotHere bool `json:"notHere,omitempty"`
	// Overlays: Forked services run in the overlay; the others are the
	// base's, reached through proxies.
	Forked  bool   `json:"forked"`
	Changed string `json:"changed,omitempty"` // what changed in the worktree, if anything
	Suggest string `json:"suggest,omitempty"` // "fork: …" or "redeploy: …"
	Pinned  bool   `json:"pinned,omitempty"`  // unforked on purpose; sync leaves it
	// Shared is the team whose shared server this is, when it runs on one:
	// the container is the team's, so members can't exec, read logs or stop it.
	Shared string `json:"shared,omitempty"`
	// Team: a base's service that is its team's base, on that team's
	// server: members don't move or stop it.
	Team string `json:"team,omitempty"`
	// NetworkOf is the service whose network this one shares
	// (network_mode: service:X): it runs and moves with that one.
	NetworkOf string `json:"networkOf,omitempty"`
	// NetworkMode is "host" for a service in its machine's own network,
	// which moves only when shifted, and "none" for one with no network.
	NetworkMode string `json:"networkMode,omitempty"`
	// Own: the project shares this service with a team, but this person
	// (or this worktree) runs a server of their own (`team own`).
	Own bool `json:"own,omitempty"`
	// Default is a base service's default placement as written (local,
	// remote, a role, or a node name from the compose file), DefaultFrom
	// where it came from (file, compose, inferred), DefaultNode the node it
	// resolved to. Placed: it runs elsewhere, by `displacer shift`.
	Default     string `json:"default,omitempty"`
	DefaultFrom string `json:"defaultFrom,omitempty"`
	DefaultNode string `json:"defaultNode,omitempty"`
	Placed      bool   `json:"placed,omitempty"`
	// URL is the service through the host router, if it has an HTTP port.
	URL string `json:"url,omitempty"`
	// HostPorts are where this machine reaches its ports: in an overlay, a
	// fork's allocated ports, else the base's.
	HostPorts []HostPort `json:"hostPorts,omitempty"`
	// Replicas is how many containers run a service with replicas
	// (deploy.replicas) where it runs, and Ready how many of them are
	// running and healthy. Both are 0 for a service that runs one, or
	// that runs one because its node can't run more.
	Replicas int `json:"replicas,omitempty"`
	Ready    int `json:"ready,omitempty"`
}

// TeamBaseStatus is the team's base an instance runs on.
type TeamBaseStatus struct {
	Team     string    `json:"team"`
	Node     string    `json:"node"`              // the server it runs on
	Repo     string    `json:"repo,omitempty"`    // owner/name on GitHub
	Project  string    `json:"project,omitempty"` // the team's compose project
	SHA      string    `json:"sha,omitempty"`     // main as it runs
	Services []string  `json:"services,omitempty"`
	Updated  time.Time `json:"updated,omitzero"`
	Error    string    `json:"error,omitempty"` // the last update's, if it failed
}

// HostPort is a container port reachable on this machine at IP:Host.
type HostPort struct {
	Container int    `json:"container"`
	IP        string `json:"ip"`
	Host      int    `json:"host"`
	// Replica is the one of the service's replicas the port reaches, from
	// 1, when a published range gives each its own; 0 for any of them.
	Replica int `json:"replica,omitempty"`
}

// Addr is "ip:port".
func (h HostPort) Addr() string { return net.JoinHostPort(h.IP, strconv.Itoa(h.Host)) }

// PlaceResult is what placing a service did: where it went from and to,
// how long it took, and notes for the person who asked.
type PlaceResult struct {
	Service  string   `json:"service"`
	From     string   `json:"from"`
	To       string   `json:"to"`
	Duration string   `json:"duration"`
	Notes    []string `json:"notes,omitempty"`
	// A move that carried volumes: how long callers waited (stop, copy,
	// start) and how many bytes of volume archive it copied.
	Paused string `json:"paused,omitempty"`
	Copied int64  `json:"copied,omitempty"`
}

// PlaceOptions change how Place moves a service.
type PlaceOptions struct {
	// Fresh skips copying the service's volumes: it uses the target
	// node's own, as before volumes moved.
	Fresh bool `json:"fresh,omitempty"`
	// Own runs a service marked share: team on a server of this person's
	// own, starting from a copy of their databases on the team's; Shared
	// goes back to the team's, copying them back (own.go).
	Own    bool `json:"own,omitempty"`
	Shared bool `json:"shared,omitempty"`
	// KeepAside: when the target already has data in one of the volumes,
	// keep it under a dated name and copy over it, instead of refusing.
	// Going home and back do this: the copy being moved is the newer one.
	KeepAside bool `json:"keepAside,omitempty"`
	// home: this move is going home, so svc remembers where it came from
	// (Away). Only Home sets it: a shift here by hand is an ordinary move.
	home bool
}
