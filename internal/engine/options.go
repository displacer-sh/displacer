package engine

import "time"

// Options are a workload's compose settings for how it runs, beyond the
// rest of Spec. The fields are wire.RunOptions's, so a node converts one
// to the other directly; the comments there say what each holds. An
// engine that can't apply one lists its compose name in Caps.Unsupported
// and refuses a Spec that sets it.
type Options struct {
	WorkingDir      string
	Labels          map[string]string
	CapAdd          []string
	CapDrop         []string
	Privileged      bool
	Devices         []string
	ExtraHosts      []string
	Tmpfs           []string
	ShmSize         int64
	Ulimits         []string
	Init            *bool
	StopSignal      string
	StopGracePeriod time.Duration
	ReadOnly        bool
	SecurityOpt     []string
	Sysctls         map[string]string
	Tty             bool
	StdinOpen       bool
	Hostname        string
	Platform        string
	PullPolicy      string
}
