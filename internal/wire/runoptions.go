package wire

import "time"

// RunOptions are a service's compose settings for how its container runs,
// beyond its image, command, environment, ports and volumes
// (ServiceSpec.Run). Every field is optional, and a node without
// FeatRunOptions is refused a spec that sets any (GateSpec): running
// without them would be wrong. engine.Options has the same fields, so a
// node converts one to the other directly.
type RunOptions struct {
	WorkingDir string `json:"workingDir,omitempty"`
	// Labels are the service's own labels. displacer's io.displacer.*
	// labels win over them.
	Labels  map[string]string `json:"labels,omitempty"`
	CapAdd  []string          `json:"capAdd,omitempty"`
	CapDrop []string          `json:"capDrop,omitempty"`
	// Privileged, CapAdd, Devices and SecurityOpt reach past the
	// container (HostReaching).
	Privileged bool `json:"privileged,omitempty"`
	// Devices are "host:container:permissions".
	Devices []string `json:"devices,omitempty"`
	// ExtraHosts are "name:ip".
	ExtraHosts []string `json:"extraHosts,omitempty"`
	// Tmpfs are "path" or "path:options", as Docker's --tmpfs.
	Tmpfs []string `json:"tmpfs,omitempty"`
	// ShmSize is /dev/shm's size in bytes; 0 is the engine's default.
	ShmSize int64 `json:"shmSize,omitempty"`
	// Ulimits are "name=soft:hard", as Docker's --ulimit.
	Ulimits         []string          `json:"ulimits,omitempty"`
	Init            *bool             `json:"init,omitempty"`
	StopSignal      string            `json:"stopSignal,omitempty"`
	StopGracePeriod time.Duration     `json:"stopGracePeriod,omitempty"`
	ReadOnly        bool              `json:"readOnly,omitempty"`
	SecurityOpt     []string          `json:"securityOpt,omitempty"`
	Sysctls         map[string]string `json:"sysctls,omitempty"`
	Tty             bool              `json:"tty,omitempty"`
	StdinOpen       bool              `json:"stdinOpen,omitempty"`
	Hostname        string            `json:"hostname,omitempty"`
	// Platform is "os/arch[/variant]", such as linux/amd64.
	Platform string `json:"platform,omitempty"`
	// PullPolicy is compose's pull_policy: always, never or missing. ""
	// is missing.
	PullPolicy string `json:"pullPolicy,omitempty"`
}

// The pull policies a node acts on (compose.runOptions says how compose's
// others map onto them).
const (
	PullAlways  = "always"
	PullNever   = "never"
	PullMissing = "missing"
)

// Names is the compose attributes o sets, in compose's own words and a
// fixed order: what a refusal names.
func (o *RunOptions) Names() []string {
	if o == nil {
		return nil
	}
	set := []struct {
		name string
		on   bool
	}{
		{"working_dir", o.WorkingDir != ""},
		{"labels", len(o.Labels) > 0},
		{"cap_add", len(o.CapAdd) > 0},
		{"cap_drop", len(o.CapDrop) > 0},
		{"privileged", o.Privileged},
		{"devices", len(o.Devices) > 0},
		{"extra_hosts", len(o.ExtraHosts) > 0},
		{"tmpfs", len(o.Tmpfs) > 0},
		{"shm_size", o.ShmSize != 0},
		{"ulimits", len(o.Ulimits) > 0},
		{"init", o.Init != nil},
		{"stop_signal", o.StopSignal != ""},
		{"stop_grace_period", o.StopGracePeriod != 0},
		{"read_only", o.ReadOnly},
		{"security_opt", len(o.SecurityOpt) > 0},
		{"sysctls", len(o.Sysctls) > 0},
		{"tty", o.Tty},
		{"stdin_open", o.StdinOpen},
		{"hostname", o.Hostname != ""},
		{"platform", o.Platform != ""},
		{"pull_policy", o.PullPolicy != "" && o.PullPolicy != PullMissing},
	}
	var out []string
	for _, s := range set {
		if s.on {
			out = append(out, s.name)
		}
	}
	return out
}

// HostReaching is the attributes o sets that give a container more of its
// host than a container has: an agent shared by a team lets only its
// admins run them.
func (o *RunOptions) HostReaching() []string {
	if o == nil {
		return nil
	}
	var out []string
	if o.Privileged {
		out = append(out, "privileged")
	}
	if len(o.CapAdd) > 0 {
		out = append(out, "cap_add")
	}
	if len(o.Devices) > 0 {
		out = append(out, "devices")
	}
	if len(o.SecurityOpt) > 0 {
		out = append(out, "security_opt")
	}
	return out
}
