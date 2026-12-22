package wire

import "fmt"

// ServiceSpec describes a real service container to run on a node.
type ServiceSpec struct {
	Project    string   `json:"project"`
	Service    string   `json:"service"`
	Image      string   `json:"image"`
	Pull       bool     `json:"pull"` // false for images built by displacer
	Cmd        []string `json:"cmd,omitempty"`
	Entrypoint []string `json:"entrypoint,omitempty"`
	User       string   `json:"user,omitempty"` // "" is the image's user
	Env        []string `json:"env,omitempty"`
	Ports      []int    `json:"ports,omitempty"`
	Binds      []string `json:"binds,omitempty"`
	// VolumeRequests maps a named volume in Binds to its x-displacer.size
	// in bytes (engine.Spec.VolumeRequests). An older agent ignores it.
	VolumeRequests map[string]int64 `json:"volumeRequests,omitempty"`
	Healthcheck    *Healthcheck     `json:"healthcheck,omitempty"`
	// DependsOn is the service's depends_on, and Sleep its x-displacer.sleep:
	// an agent that sleeps idle services goes by them.
	DependsOn []string `json:"dependsOn,omitempty"`
	Sleep     string   `json:"sleep,omitempty"`
	// Conditions is each of DependsOn's depends_on condition: DependsStarted,
	// DependsHealthy or DependsCompleted. A node wakes a sleeping dependency
	// only as far as it says. Without it, from an older laptop, a node
	// waits for every dependency to be ready, as it always has. A node
	// without FeatDependsConditions gets the spec without it.
	Conditions map[string]string `json:"conditions,omitempty"`
	// Memory (bytes) and NanoCPUs limit the container; 0 is the node's
	// default (none, or an agent's per-service default under owner limits).
	Memory   int64 `json:"memory,omitempty"`
	NanoCPUs int64 `json:"nanoCPUs,omitempty"`
	// Fingerprint is the container's inputs, hashed (a label): a team
	// base's, set by the agent that runs it, or a laptop's service, set
	// by its controller so the next daemon start can keep it running.
	Fingerprint string `json:"fingerprint,omitempty"`
	// Environment names the team environment whose secrets the container
	// gets (node.Options.Secrets): a name only, never values. Env above
	// is the container's own variables, so this one has the longer name.
	Environment string `json:"environment,omitempty"`
	// Job is a one-shot service (compose.Service.Job): it runs with no
	// restart policy, and RunService returns once it has exited 0.
	Job bool `json:"job,omitempty"`
	// Run is the rest of the service's compose settings for its container
	// (working_dir, cap_add, tmpfs and others): nil sets none. A node
	// without FeatRunOptions is refused a spec that sets any.
	Run *RunOptions `json:"run,omitempty"`
	// NetworkOf is the service whose network this one shares (compose's
	// network_mode: service:X): it runs in X's container's network on the
	// same node, with no ports of its own. A node without FeatNetworkOf is
	// refused it.
	NetworkOf string `json:"networkOf,omitempty"`
	// NetworkMode is "host" for a service in its machine's own network,
	// reached on the machine's ports, and "none" for one with no network
	// (compose's network_mode); "" for the project's network. A node
	// without FeatNetworkMode is refused it.
	NetworkMode string `json:"networkMode,omitempty"`
	// Aliases are the service's other names in its project's network
	// (its compose container_name). A node without FeatAliases gets the
	// spec without them: the service runs, reached by its name alone.
	Aliases []string `json:"aliases,omitempty"`
	// VolumeOptions maps a named volume in Binds to how the node makes it:
	// compose's top-level driver, driver_opts and labels. A volume left
	// out is a plain one. A node without FeatVolumeOptions gets the spec
	// without them, and makes every volume plain.
	VolumeOptions map[string]VolumeOptions `json:"volumeOptions,omitempty"`
	// Secrets are the service's compose secrets and configs, contents
	// and all: the node puts each in the container before it starts. The
	// two differ only in their default target, which the laptop has
	// already applied, so they share this field. A node
	// without FeatSecretFiles is refused a spec that has any.
	Secrets []SecretFile `json:"secrets,omitempty"`
	// Sources are the named volumes in Binds that hold a copy of the
	// laptop's source (OpSource). Before the service starts, the node
	// gives each to the user the container runs as, so the service can
	// write in its source as it could in a bind mount. A node without
	// FeatSyncedSource is refused a spec that has any.
	Sources []string `json:"sources,omitempty"`
	// NoWait makes RunService return once the container has started,
	// rather than once it is ready (or, for a job, has finished): the
	// caller waits with MWaitService where it needs to. A node without
	// FeatWaitService gets the spec without it, and waits as before.
	NoWait bool `json:"noWait,omitempty"`
	// Replicas is how many containers run the service here, compose's
	// deploy.replicas or scale; 0 and 1 are one. They all hold the
	// service's name, and a stream to it goes to one that's ready, in
	// turn. ReplicaAliases are each one's own name besides, as compose
	// names its containers ("app-worker-2" for the second). A node
	// without FeatReplicas gets the spec without them and runs one.
	Replicas       int      `json:"replicas,omitempty"`
	ReplicaAliases []string `json:"replicaAliases,omitempty"`
	// Restart is compose's restart policy (RestartNo, RestartAlways,
	// "on-failure[:N]"); "" is RestartUnlessStopped. With no or on-failure
	// a container that exits 0 stays exited, and the node reports it done,
	// as it does a job. A node without FeatRestart gets the spec without
	// it, and restarts the service unless it's stopped.
	Restart string `json:"restart,omitempty"`
}

// The values of ServiceSpec.Conditions: depends_on's service_started,
// service_healthy and service_completed_successfully.
const (
	DependsStarted   = "started"
	DependsHealthy   = "healthy"
	DependsCompleted = "completed"
)

// MaxSecretSize is the most a secret file may hold, in bytes.
const MaxSecretSize = 1 << 20

// SecretFile is one secret or config file as a container gets it
// (ServiceSpec.Secrets). Data is its contents, which may be a credential:
// they're never logged, labeled or saved, and String and GoString leave
// them out.
type SecretFile struct {
	// Name is the compose secret's or config's name, for messages.
	Name string `json:"name"`
	// Target is the absolute path of the file in the container.
	Target string `json:"target"`
	Data   []byte `json:"data,omitempty"`
	// Mode is the file's permission bits; 0 is 0444.
	Mode uint32 `json:"mode,omitempty"`
	// UID and GID own the file; "" is root.
	UID string `json:"uid,omitempty"`
	GID string `json:"gid,omitempty"`
}

// String names the secret and its size, never its contents.
func (f SecretFile) String() string {
	return fmt.Sprintf("secret %s at %s (%d bytes)", f.Name, f.Target, len(f.Data))
}

// GoString is String, so %#v leaves the contents out too.
func (f SecretFile) GoString() string { return f.String() }

// VolumeOptions is how a node makes one named volume (ServiceSpec.
// VolumeOptions). An empty Driver is the engine's own: local, on Docker.
type VolumeOptions struct {
	Driver     string            `json:"driver,omitempty"`
	DriverOpts map[string]string `json:"driverOpts,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
}

// Tmpfs reports whether the volume is a tmpfs, held in memory: a local
// volume whose driver_opts say type tmpfs. It has nothing to keep.
func (o VolumeOptions) Tmpfs() bool {
	return (o.Driver == "" || o.Driver == "local") && o.DriverOpts["type"] == "tmpfs"
}

// Outside reports whether the volume's data lives outside the engine's
// own storage on its node: another volume driver (a plugin), or driver_opts
// that name a device (a host path, an NFS or CIFS share) other than tmpfs.
func (o VolumeOptions) Outside() bool {
	if o.Driver != "" && o.Driver != "local" {
		return true
	}
	return len(o.DriverOpts) > 0 && !o.Tmpfs()
}

// Zero reports whether the options ask for nothing but a plain volume.
func (o VolumeOptions) Zero() bool {
	return o.Driver == "" && len(o.DriverOpts) == 0 && len(o.Labels) == 0
}

// Healthcheck is a service's compose healthcheck. Its durations are in
// nanoseconds, as a time.Duration counts them. StartPeriod and
// StartInterval go only to a node with FeatHealthStart.
type Healthcheck struct {
	Test     []string `json:"test"`
	Interval int64    `json:"interval,omitempty"`
	Timeout  int64    `json:"timeout,omitempty"`
	Retries  int      `json:"retries,omitempty"`
	// StartPeriod is how long a slow start has: checks that fail in it
	// don't count toward Retries.
	StartPeriod int64 `json:"startPeriod,omitempty"`
	// StartInterval is the time between checks in StartPeriod.
	StartInterval int64 `json:"startInterval,omitempty"`
}

// ProxySpec asks a node to stand in for a service that runs on Target.
type ProxySpec struct {
	Project string `json:"project"`
	Service string `json:"service"`
	Ports   []int  `json:"ports"`
	Target  string `json:"target"` // node name where the real service runs
	// TargetProject, when set, is the project (instance) to reach on
	// Target instead of Project: an overlay's stand-in for a base service.
	TargetProject string `json:"targetProject,omitempty"`
	// Hold keeps new connections waiting, retrying Target, while the
	// service moves there, instead of refusing them. A node that holds
	// answers once the connections it let through just before have
	// finished (or a second has passed), and on release lets the waiting
	// ones go a few at a time.
	Hold bool `json:"hold,omitempty"`
	// Aliases are the service's other names, which the stand-in holds
	// too (ServiceSpec.Aliases). A node without FeatAliases ignores them.
	Aliases []string `json:"aliases,omitempty"`
}

// Ref names a project, or one of its services, for the methods that need
// nothing more (MRemoveService, MStatus, MLogs, MTeardown and others).
type Ref struct {
	Project string `json:"project"`
	Service string `json:"service,omitempty"`
	Tail    int    `json:"tail,omitempty"` // logs only
}

// ExecParams runs Cmd in a project's real service container (MExec).
type ExecParams struct {
	Project string   `json:"project"`
	Service string   `json:"service"`
	Cmd     []string `json:"cmd"`
	Env     []string `json:"env,omitempty"`
}

// ExecResult is how an exec ended (MExec's result).
type ExecResult struct {
	ExitCode int    `json:"exitCode"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
}

// ImageParams names an image (MEnsureImage).
type ImageParams struct {
	Image string `json:"image"`
}

// ImageWarmed is what warming an image did (MWarmImage).
type ImageWarmed struct {
	Pulled bool  `json:"pulled"` // false: it was already there
	Bytes  int64 `json:"bytes,omitempty"`
}

// BuildParams are OpBuild's header params: the tag to give the image and
// the Dockerfile to build with, if not the default.
type BuildParams struct {
	Tag        string `json:"tag"`
	Dockerfile string `json:"dockerfile,omitempty"`
	// Args are compose's build.args and Target its build.target. A node
	// without FeatBuildArgs is refused a build that sets either
	// (GateBuild): the image would come out wrong.
	Args   map[string]string `json:"args,omitempty"`
	Target string            `json:"target,omitempty"`
}

// ContainerState is one row of a node's status.
type ContainerState struct {
	Service string `json:"service"`
	Role    string `json:"role"` // "service" or "proxy"
	State   string `json:"state"`
	Status  string `json:"status"`
	Image   string `json:"image"`
	// Shared is the team whose shared server this service is, if it is
	// one (MUseShared): the container is the team's, not the owner's.
	Shared string `json:"shared,omitempty"`
	// Fingerprint is the service container's fingerprint label, if it has
	// one. An agent older than it leaves it out, and its containers are
	// started again rather than kept.
	Fingerprint string `json:"fingerprint,omitempty"`
	// LabelSchema is the version of the label set the container was made
	// with (engine.LabelSchema). An agent older than it leaves it out, and
	// 0 reads as 1, as does a container made before the label existed.
	LabelSchema int `json:"labelSchema,omitempty"`
	// Ports are a service container's ports: the spec's, and the TCP ports
	// its image exposes, which a compose network reaches by name too. The
	// controller stands in for all of them on other nodes. An agent
	// without FeatImagePorts leaves them out, and its services are reached
	// on the compose file's ports alone.
	Ports []int `json:"ports,omitempty"`
	// Replicas is how many containers a service with replicas runs here,
	// and Ready how many of them are running and, if they have a
	// healthcheck, healthy. The row is the whole set: its State and Status
	// are a running one's when any is. Both are 0 for a service that runs
	// one, and from an agent without FeatReplicas.
	Replicas int `json:"replicas,omitempty"`
	Ready    int `json:"ready,omitempty"`
}

// TeamInfo is the owner's team on a machine (its own team); "" for none.
type TeamInfo struct {
	Team string `json:"team"`
}
