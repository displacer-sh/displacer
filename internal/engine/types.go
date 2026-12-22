package engine

import (
	"fmt"
	"net/netip"
	"time"
)

// Spec is one workload to create.
type Spec struct {
	Name       string
	Image      string
	Cmd        []string
	Entrypoint []string
	// User is "user", "uid", "user:group" or "uid:gid". Empty runs as the
	// image's user.
	User   string
	Env    []string
	Labels map[string]string
	// Ports are the TCP ports the node reaches the workload on. Each shows
	// up in Workload.Ports.
	Ports []int
	// Binds are "src:dst[:ro]" mounts, where src is a volume name or a
	// host path.
	Binds []string
	// Sources are the volumes in Binds that are synced sources' copies
	// (SourceHelpers).
	Sources []string
	// VolumeRequests maps a volume in Binds to the size it asks for, in
	// bytes, when the compose file names one. An engine that sizes
	// volumes up front, like Kubernetes, makes a new one that size.
	// Docker ignores it.
	VolumeRequests map[string]int64
	// VolumeOptions maps a volume in Binds to how the engine makes it, when
	// the compose file names a driver, driver_opts or labels for it.
	VolumeOptions map[string]VolumeOptions
	// Options are the rest of the service's compose settings.
	Options Options
	// NetworkOf is the workload whose network this one joins, by its
	// name: it then has no Scope, Aliases or Ports of its own.
	NetworkOf string
	// NetworkMode is NetworkHost for a workload in its machine's own
	// network, which listens on the machine's Ports itself (nothing
	// published, and Workload.Ports reports them on the machine's
	// loopback), or NetworkNone for one with no network. Either has no
	// Scope or Aliases. "" is the usual: in Scope.
	NetworkMode string
	// Scope is where the workload runs, as made by EnsureScope.
	Scope string
	// Aliases are the workload's names in Scope.
	Aliases []string
	Health  *Healthcheck
	// Memory is a limit in bytes. Zero means no limit.
	Memory int64
	// NanoCPUs is a limit in billionths of a CPU. Zero means no limit.
	NanoCPUs int64
	// Job is a one-shot workload. It's never restarted.
	Job bool
	// Restart is when the engine starts the workload again after it
	// exits; the zero value is unless it's stopped. A job ignores it.
	Restart Restart
	// Built means Image is a tag ImageBuild made on this engine, not a
	// registry's name.
	Built bool
	// PullAuth is the login to pull Image with, in Docker's X-Registry-Auth
	// form (base64url JSON). Empty pulls anonymously. An engine that pulls
	// as it runs a workload, like Kubernetes, uses it then. Docker has
	// already pulled by the time it creates the workload.
	PullAuth string
	// BuildRegistry, for a Built image, is the registry prefix ImageBuild
	// pushed it to (Build.Push). Empty means the engine's own registry.
	// PullAuth is then that registry's login.
	BuildRegistry string
	// Files are put in the workload once it's made, before it starts: a
	// service's file secrets. An engine that can't lists "secrets" in
	// Caps.Unsupported and refuses a Spec with any.
	Files []File
}

// File is one file put in a workload (Spec.Files). Data may be a secret:
// String and GoString leave it out.
type File struct {
	Path string // absolute, in the workload
	Data []byte
	Mode uint32 // permission bits
	UID  int
	GID  int
}

// String names the file and its size, never its contents.
func (f File) String() string { return fmt.Sprintf("%s (%d bytes)", f.Path, len(f.Data)) }

// GoString is String, so %#v leaves the contents out too.
func (f File) GoString() string { return f.String() }

// Build is one image build.
type Build struct {
	Tag, Dockerfile string
	// Push is a team registry prefix to push to, for an engine that runs
	// builds from a registry, like Kubernetes. Empty means the engine's
	// own place. Docker builds stay on the engine and ignore it.
	Push string
	// PushAuth is Push's login, in the same form as Spec.PullAuth.
	PushAuth string
	// Args are the build's arguments and Target the stage it builds;
	// empty for none and the last stage.
	Args   map[string]string
	Target string
	// Login is the login a build pulls ref (a base image) with, in the
	// same form as Spec.PullAuth; "" is anonymous. Nil pulls every base
	// anonymously. Docker offers it to BuildKit; Kubernetes ignores it.
	Login func(ref string) string
}

// Healthcheck is a compose healthcheck.
type Healthcheck struct {
	Test          []string
	Interval      time.Duration
	Timeout       time.Duration
	Retries       int
	StartPeriod   time.Duration // checks that fail in it don't count
	StartInterval time.Duration // between checks in StartPeriod
}

// State is a workload's lifecycle state. The values are Docker's, and
// other engines map their own states onto them.
type State string

// The states a workload can be in.
const (
	StateCreated    State = "created"
	StateRunning    State = "running"
	StateRestarting State = "restarting"
	StatePaused     State = "paused"
	StateExited     State = "exited"
	StateDead       State = "dead"
	StateRemoving   State = "removing"
)

// The values of Workload.Health. It's empty when a workload has no
// healthcheck.
const (
	HealthStarting  = "starting"
	HealthHealthy   = "healthy"
	HealthUnhealthy = "unhealthy"
)

// Workload is one workload as the engine reports it.
type Workload struct {
	ID string
	// Name is the workload's name, without Docker's leading "/".
	Name   string
	Labels map[string]string
	// Image is the image as the Spec named it.
	Image   string
	ImageID string
	State   State
	// Status is the engine's own words, such as "Up 3 minutes".
	Status string
	// ExitCode and Health are known from Inspect, not List.
	ExitCode int
	Health   string
	// Restarts is how many times the engine has restarted it after it
	// exited, by its restart policy, known from Inspect.
	Restarts int
	// IPs are its own addresses, where the node can probe its ports.
	IPs []netip.Addr
	// Ports maps each port in its Spec to the address the node reaches it
	// at, such as "127.0.0.1:49153" on Docker.
	Ports map[int]string
	// Volumes names the volumes it mounts writable, known from Inspect.
	// An engine whose Remove already lets a workload shut down, as
	// Kubernetes's does, may leave it empty.
	Volumes []string
}

// Running reports whether the workload is running.
func (w Workload) Running() bool { return w.State == StateRunning }

// Stopped reports whether the workload ran and ended.
func (w Workload) Stopped() bool { return w.State == StateExited || w.State == StateDead }

// Scope is a scope as EnsureScope made it.
type Scope struct {
	Name string
	// ListenHost is the address the node listens on for the scope's
	// stand-ins.
	ListenHost string
	// TargetHost is the address a stand-in connects to to reach those
	// listeners.
	TargetHost string
}

// StandIn holds a service's name in a scope while it runs elsewhere.
type StandIn struct {
	// Name is the stand-in workload's own name.
	Name  string
	Scope string
	// Alias is the service's name, which the stand-in holds in Scope.
	Alias string
	// Aliases are the service's other names, which it holds too.
	Aliases []string
	// Image runs the stand-in, on engines that need one.
	Image string
	// Labels are displacer's labels, as on any workload.
	Labels map[string]string
	// Secret goes on the StandInTag line of every connection.
	Secret string
	// Targets maps each service port to the node's listener port on
	// Scope.ListenHost.
	Targets map[int]int
}

// StandInTag starts the line a stand-in sends first on every connection
// it forwards to the node's listener. The line is StandInTag, the secret,
// a space, the caller's address in the scope, and "\n". The node refuses
// a connection without it and counts traffic by the caller.
const StandInTag = "SW2 "

// ExecResult is what a command run in a workload printed and how it ended.
type ExecResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// Usage is one workload's counters at one moment.
type Usage struct {
	// Read is when the counters were read.
	Read time.Time
	// CPU is nanoseconds of CPU used since the workload started.
	CPU uint64
	// Mem is the working set: memory in use less inactive file cache.
	Mem uint64
	// RxB is bytes received on all interfaces since the workload started.
	RxB uint64
	// TxB is bytes sent, counted as RxB is.
	TxB uint64
	// Online is the number of CPUs the workload sees.
	Online int
}

// Info is what an engine says about the machine it runs on.
type Info struct {
	CPUs     int
	MemTotal uint64
	// RootDir is where the engine keeps its data, on its own filesystem.
	RootDir string
	// Provider is the cloud the engine's machines are in, by its host
	// mark's key, when the engine says (a cluster's nodes do); else "".
	Provider string
	// Arch is the CPU architecture workloads run on, as Go names it
	// (amd64, arm64); "" when the engine can't tell, or its machines
	// differ.
	Arch string
}

// GoArch is a machine's architecture as uname and Docker name it
// (x86_64, aarch64), named as Go does (amd64, arm64). Other names pass
// through.
func GoArch(machine string) string {
	switch machine {
	case "x86_64", "x86-64":
		return "amd64"
	case "aarch64", "armv8":
		return "arm64"
	}
	return machine
}

// VolumeState is what a node knows about one named volume.
type VolumeState struct {
	Exists bool
	Empty  bool
	// Size is in bytes, or -1 if the engine didn't say.
	Size int64
}

// VolumeOptions is how a named volume is made: compose's top-level
// driver, driver_opts and labels. An empty Driver is the engine's own.
type VolumeOptions struct {
	Driver     string
	DriverOpts map[string]string
	Labels     map[string]string
}

// Tmpfs reports whether the volume is a tmpfs, held in memory: a local
// volume whose driver_opts say type tmpfs. It has nothing to keep.
func (o VolumeOptions) Tmpfs() bool {
	return (o.Driver == "" || o.Driver == "local") && o.DriverOpts["type"] == "tmpfs"
}

// NewVolume is a volume VolumeImport makes.
type NewVolume struct {
	Labels map[string]string
	// Size is what the compose file says the volume should hold, in
	// bytes. It's 0 if the file says nothing.
	Size int64
	// Data is how many bytes are about to be copied in, as the source
	// measured them. It's 0 or less if unknown. An engine that sizes
	// volumes up front leaves room for it when Size is 0.
	Data int64
}

// ImageInfo is what displacer needs to know about a present image.
type ImageInfo struct {
	ID   string
	Size int64
	// Ports are the TCP ports the image exposes (EXPOSE), sorted. On a
	// compose network they're reachable whether the compose file names
	// them or not. An engine that can't read them leaves them out.
	Ports []int
	// User is the user its containers run as when the compose file names
	// none ("1000", "node", "node:node"); "" is root.
	User string
}

// Restart is when an engine starts a workload again after it exits:
// compose's restart policy.
type Restart struct {
	// Policy is RestartNo, RestartAlways, RestartOnFailure, or "" for
	// unless it's stopped.
	Policy string
	// MaxRetries bounds RestartOnFailure's restarts; 0 is no bound.
	MaxRetries int
}

// Restart policies (Restart.Policy).
const (
	RestartNo        = "no"
	RestartAlways    = "always"
	RestartOnFailure = "on-failure"
)
