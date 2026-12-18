package controller

import (
	"context"
	"errors"
	"io"
	"net"

	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/wire"
)

// Node is a placement target: the local runtime, or an agent over the mesh.
type Node interface {
	Name() string
	RunService(ctx context.Context, s wire.ServiceSpec) error
	// WaitService waits for a service RunService started with NoWait to
	// be ready, or a job to finish. Only a node with FeatWaitService is
	// asked: one without it waited in RunService.
	WaitService(ctx context.Context, ref wire.Ref) error
	RemoveService(ctx context.Context, ref wire.Ref) error
	RunProxy(ctx context.Context, p wire.ProxySpec) error
	RemoveProxy(ctx context.Context, ref wire.Ref) error
	Status(ctx context.Context, project string) ([]wire.ContainerState, error)
	Logs(ctx context.Context, ref wire.Ref) (string, error)
	Exec(ctx context.Context, p wire.ExecParams) (wire.ExecResult, error)
	Teardown(ctx context.Context, project string) error
	Build(ctx context.Context, p wire.BuildParams, tarCtx io.Reader) error
	Dial(ctx context.Context, project, service string, port int) (net.Conn, error)
	// Stats samples the node's Docker engine; Traffic is what its proxies
	// for a project carried. An agent older than these answers
	// ErrUnsupported.
	Stats(ctx context.Context) (wire.MachineStats, error)
	// Caps is what the node's engine can do; an older agent is a Docker one.
	Caps(ctx context.Context) (wire.Caps, error)
	Traffic(ctx context.Context, project string) ([]wire.Traffic, error)
	// Volumes and the rest move a service's data (volumes.go). An agent
	// older than these answers ErrUnsupported. progress is heard only from
	// this machine's node.
	Volumes(ctx context.Context, p wire.VolumesParams) (wire.VolumesInfo, error)
	ExpectVolume(ctx context.Context, t wire.VolumeTransfer, progress node.Progress) error
	SendVolume(ctx context.Context, t wire.VolumeTransfer, progress node.Progress) (wire.VolumeCopied, error)
	RemoveVolume(ctx context.Context, p wire.VolumeParams) error
	EnsureImage(ctx context.Context, image string) error
	// WarmImage pulls a registry image ahead of a move, if the node lacks
	// it (warm.go). An agent older than it answers ErrUnsupported.
	WarmImage(ctx context.Context, image string) (wire.ImageWarmed, error)
	// ForgetBuilds deletes the caller's builds of gone instances (builds.go).
	ForgetBuilds(ctx context.Context, p wire.ForgetBuilds) (wire.ForgotBuilds, error)
	// RenameVolume keeps a volume under another name (home_aside.go).
	RenameVolume(ctx context.Context, p wire.VolumeRename) error
	// UseShared uses the team's shared server for a service, if this
	// owner is on a team there; SharedDatabase makes and drops worktrees'
	// databases on it (shared.go). An agent older than teams answers
	// ErrUnsupported; this machine shares nothing.
	UseShared(ctx context.Context, p wire.SharedParams) (wire.SharedServer, error)
	SharedDatabase(ctx context.Context, p wire.SharedDatabaseParams) (wire.SharedDatabase, error)
	// Team is this owner's team on the node, "" for none.
	Team(ctx context.Context) (string, error)
	// TeamBase joins (or leaves) the team's base of a project on the node
	// (teambase.go). An agent older than team bases answers ErrUnsupported.
	TeamBase(ctx context.Context, p wire.TeamBaseParams) (wire.TeamBase, error)
	// DumpDB writes a database to w; RestoreDB makes a database a fresh
	// one holding the dump in r, keeping what was there aside (own.go).
	DumpDB(ctx context.Context, p wire.DBStream, w io.Writer) error
	RestoreDB(ctx context.Context, p wire.DBStream, r io.Reader) (wire.DBRestored, error)
}

// Nodes is every node a controller may place on. The daemon owns it.
type Nodes interface {
	Local() Node
	// Get returns a node by name, connected or not.
	Get(name string) Node
	// Ensure connects to a node, waiting for it; an unknown node is an error.
	Ensure(ctx context.Context, name string) error
	// Info is a node's connection state.
	Info(name string) NodeStatus
	// Known reports whether a node by that name exists: this machine or a
	// team machine, connected or not.
	Known(name string) bool
}

// NodeStatus is one node an instance uses.
type NodeStatus struct {
	Name      string `json:"name"`
	Local     bool   `json:"local,omitempty"`
	Connected bool   `json:"connected"`
	// Connecting: not up yet, but its link was only just added.
	Connecting bool   `json:"connecting,omitempty"`
	Path       string `json:"path,omitempty"` // direct, p2p or relay
	Via        string `json:"via,omitempty"`
	// Build is the displacer build it said it runs, Legacy whether it's
	// from before versions, and Compat how it fits with this machine's
	// build (versions.go). Left out until it has connected once.
	Build  string       `json:"build,omitempty"`
	Legacy bool         `json:"legacy,omitempty"`
	Compat *wire.Compat `json:"compat,omitempty"`
}

// ErrNotConnected means a node's link is down.
var ErrNotConnected = errors.New("not connected")

// ErrUnsupported means a node runs a build that predates a method: it
// lacks the method's feature (featureErr, versions.go) or, from before
// versions, answered "unknown method".
var ErrUnsupported = errors.New("not supported by that node's displacer; redeploy it")
