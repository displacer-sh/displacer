package engine

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrNotFound is what every [Engine] method returns, wrapped or not, for
// something that isn't there.
var ErrNotFound = errors.New("not found")

// ErrUnsupported is what an [Engine] returns for an operation it can't do.
// [Engine.Caps] says which ahead of time.
var ErrUnsupported = errors.New("not supported by this engine")

// Engine runs workloads for one node. It's the sum of the smaller
// interfaces below, so a caller can ask for only the part it uses.
type Engine interface {
	// Kind names the engine: "docker" or "kubernetes".
	Kind() string
	// Caps says what the engine can do, so a placement can fail before
	// anything stops.
	Caps() Caps

	Workloads
	Scopes
	Volumes
	Images
	Machine
}

// Workloads create, run and look at workloads. A name or an ID works
// wherever an id is asked for.
type Workloads interface {
	// Create makes a workload from s, not started. It restarts by
	// s.Restart, unless stopped when that's "". A job never restarts.
	Create(ctx context.Context, s Spec) (id string, err error)
	// Start starts a created or stopped workload.
	Start(ctx context.Context, id string) error
	// Stop stops a workload, giving it timeout to exit, and keeps it, so
	// Start brings it back.
	Stop(ctx context.Context, id string, timeout time.Duration) error
	// Remove removes a workload, keeping its volumes. A missing one isn't
	// an error.
	Remove(ctx context.Context, id string) error
	// Inspect reports one workload, with the ExitCode and Health that List
	// leaves out.
	Inspect(ctx context.Context, id string) (Workload, error)
	// List is every workload, running or not, carrying each "key=value"
	// label given.
	List(ctx context.Context, labels ...string) ([]Workload, error)
	// Logs is the last tail lines of a workload's output.
	Logs(ctx context.Context, id string, tail int) (string, error)
	// Exec runs cmd in a running workload and waits for it. A non-zero
	// exit isn't an error.
	Exec(ctx context.Context, id string, cmd, env []string) (ExecResult, error)
	// ExecStream runs cmd with stdin and stdout attached.
	ExecStream(ctx context.Context, id string, cmd, env []string, stdin io.Reader, stdout io.Writer) error
	// Usage reads a workload's counters once.
	Usage(ctx context.Context, id string) (Usage, error)
	// Running maps the IDs of every running workload on the engine,
	// displacer's or not, to their names.
	Running(ctx context.Context) (map[string]string, error)
}

// Scopes are where an instance's workloads reach each other by name.
type Scopes interface {
	// EnsureScope makes a scope if it's missing and says where the node's
	// listeners for its stand-ins go.
	EnsureScope(ctx context.Context, name string, labels map[string]string) (Scope, error)
	// RemoveScope removes a scope.
	RemoveScope(ctx context.Context, name string) error
	// ListScopes maps the scopes carrying each label given to their labels.
	ListScopes(ctx context.Context, labels ...string) (map[string]map[string]string, error)
	// Join makes a workload reachable in a scope under aliases.
	Join(ctx context.Context, scope, id string, aliases ...string) error
	// Leave undoes Join.
	Leave(ctx context.Context, scope, id string) error
	// Members maps each workload's address in a scope to its labels.
	Members(ctx context.Context, scope string) (map[string]map[string]string, error)
	// StandIn holds a service's name and ports in a scope, sending each
	// connection to the node's listener for that port. To remove a
	// stand-in, Remove the workload it made.
	StandIn(ctx context.Context, s StandIn) error
}

// Volumes are an engine's named volumes.
type Volumes interface {
	// VolumeNames lists every named volume.
	VolumeNames(ctx context.Context) ([]string, error)
	// VolumeSizes maps volumes to their size in bytes, where the engine
	// knows it.
	VolumeSizes(ctx context.Context) (map[string]int64, error)
	// VolumeInspect reports whether a volume exists, whether it's empty,
	// and its size.
	VolumeInspect(ctx context.Context, name string) (VolumeState, error)
	// VolumeExists reports whether a volume exists.
	VolumeExists(ctx context.Context, name string) (bool, error)
	// VolumeExport streams a volume's files as a tar archive with its
	// entries under VolumeRoot.
	VolumeExport(ctx context.Context, name string) (io.ReadCloser, error)
	// VolumeImport makes the volume v in scope from a tar archive and
	// says how many bytes it read. A volume is used only by workloads in
	// the scope it was made in. Docker's volumes work in any scope.
	VolumeImport(ctx context.Context, scope, name string, v NewVolume, r io.Reader) (int64, error)
	// VolumeRemove removes a volume.
	VolumeRemove(ctx context.Context, name string) error
}

// Images are the images an engine can run.
type Images interface {
	// Image reports a present image, or ErrNotFound if it isn't here.
	Image(ctx context.Context, ref string) (ImageInfo, error)
	// PullImage pulls ref with auth, a login in Docker's X-Registry-Auth
	// form. An empty auth pulls anonymously.
	PullImage(ctx context.Context, ref, auth, platform string) error
	// EnsureImage pulls ref anonymously if it isn't here.
	EnsureImage(ctx context.Context, ref string) error
	// ImagesInUse is the IDs of the images every workload was made from.
	ImagesInUse(ctx context.Context) (map[string]bool, error)
	// ImageRemove removes an image.
	ImageRemove(ctx context.Context, ref string) error
	// ImageTags lists the tags of every present image.
	ImageTags(ctx context.Context) ([]string, error)
	// ImageBuild builds b.Tag from a tar build context.
	ImageBuild(ctx context.Context, tarCtx io.Reader, b Build) error
}

// VolumeMeasurer is an engine that can measure a volume its VolumeSizes
// left out. Some Docker hosts, OrbStack among them, report no sizes. A
// move needs the size up front when the receiving engine sizes volumes,
// as Kubernetes does.
type VolumeMeasurer interface {
	VolumeMeasure(ctx context.Context, name string) (int64, error)
}

// Attacher is an engine that runs a command in a workload with its output
// streamed as it prints (displacer run). Attach returns the command's exit
// status; an error is one it couldn't run or follow to its end. With
// a.TTY the command runs on a terminal and all it prints goes to stdout.
// Ending ctx stops the command and what it started (see [RunTagVar]),
// as far as the engine can: Attach returns once it has tried.
type Attacher interface {
	Attach(ctx context.Context, id string, a Attach, stdout, stderr io.Writer) (int, error)
}

// Attach is a command for [Attacher].
type Attach struct {
	Cmd  []string
	Env  []string // KEY=VALUE, added to the workload's own
	Dir  string   // the working directory; "" for the workload's own
	TTY  bool
	Cols int // the terminal's size, with TTY
	Rows int
}

// BuildForgetter is an engine that keeps builds outside its image store,
// as Kubernetes keeps them in registries. ForgetBuilds deletes the builds
// whose tag, as ImageTags gives it, satisfies match, except what a
// workload runs. It returns the tags it deleted. push is as for
// [BuildPruner].
type BuildForgetter interface {
	ForgetBuilds(ctx context.Context, match func(tag string) bool, push map[string]string) ([]string, error)
}

// BuildPruner is an engine that keeps its builds somewhere it must clean
// up. Kubernetes keeps them in the in-cluster registry and in the team
// registries it pushed to. The node calls PruneBuilds when it prunes
// images. push maps each team registry that takes builds, by prefix, to
// its X-Registry-Auth login.
type BuildPruner interface {
	PruneBuilds(ctx context.Context, push map[string]string) error
}

// Machine is what an engine says about where it runs.
type Machine interface {
	// Info reports the machine's CPUs, memory and data directory.
	Info(ctx context.Context) (Info, error)
	// ID tells engines apart, so two nodes sharing one can tell.
	ID(ctx context.Context) (string, error)
	// DiskUsed is how many bytes the engine's own data takes up.
	DiskUsed(ctx context.Context) (uint64, error)
}

// Caps is what an engine can do. A node reports it, as wire.Caps, to
// whoever places services there.
type Caps struct {
	// BindMounts means a workload can mount host paths.
	BindMounts bool
	// Build means ImageBuild works.
	Build bool
	// LocalImages means a built image runs from the engine's own store. An
	// engine without it needs every image in a registry.
	LocalImages bool
	// VolumeMoves means VolumeExport and VolumeImport work.
	VolumeMoves bool
	// SizedVolumes means a volume holds only what it was made for, like a
	// Kubernetes claim. A move checks its data against the volume's size
	// first.
	SizedVolumes bool
	// Unsupported is the compose attributes, by their names in
	// wire.RunOptions.Names, that the engine can't apply.
	Unsupported []string
	// SyncedSource means the engine is a SourceHelpers: it keeps services'
	// synced source.
	SyncedSource bool
}

// SourceHelpers is an engine that keeps synced sources' copies (node/
// source.go): volumes it never reaches itself, written by displacer-source
// (internal/sourcefs) in a helper, a container or pod from the helper
// image that mounts the volume at /v. A helper stays up while it's used
// and ends itself once it's been idle a while.
type SourceHelpers interface {
	// SourceExec runs args (sourcefs.Args) in volume's helper in scope,
	// starting a helper if none runs and making the volume with labels if
	// it isn't there.
	SourceExec(ctx context.Context, scope, volume string, labels map[string]string, args []string, stdin io.Reader, stdout io.Writer) error
	// OwnSource gives volume's copy to the user a container of image runs
	// as with user (compose's user:, or "" for the image's own), before the
	// service starts there. An engine may do it instead as each workload
	// with the copy in its Spec.Sources starts.
	OwnSource(ctx context.Context, scope, volume string, labels map[string]string, image, user string) error
}

// SourceRoot is where a source helper mounts its volume.
const SourceRoot = "/" + VolumeRoot

// SourceIdleMinutes is how long a source helper waits unused before it
// ends.
const SourceIdleMinutes = 30
