package wire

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
	// Aliases are the service's other names in its project's network
	// (its compose container_name). A node without FeatAliases gets the
	// spec without them: the service runs, reached by its name alone.
	Aliases []string `json:"aliases,omitempty"`
	// VolumeOptions maps a named volume in Binds to how the node makes it:
	// compose's top-level driver, driver_opts and labels. A volume left
	// out is a plain one. A node without FeatVolumeOptions gets the spec
	// without them, and makes every volume plain.
	VolumeOptions map[string]VolumeOptions `json:"volumeOptions,omitempty"`
}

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

// Healthcheck is a service's compose healthcheck. Interval and Timeout are
// in nanoseconds, as a time.Duration counts them.
type Healthcheck struct {
	Test     []string `json:"test"`
	Interval int64    `json:"interval,omitempty"`
	Timeout  int64    `json:"timeout,omitempty"`
	Retries  int      `json:"retries,omitempty"`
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
	// service moves there, instead of refusing them.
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
}

// TeamInfo is the owner's team on a machine (its own team); "" for none.
type TeamInfo struct {
	Team string `json:"team"`
}
