package wire

import "time"

// MachineStats is a node's Docker engine at one moment (MStats's result).
// CPU, memory and network are the running containers' together, which is
// what the engine can report on every platform, including a VM on a Mac.
type MachineStats struct {
	Time       time.Time `json:"time"`
	CPUs       int       `json:"cpus"`
	CPUPercent float64   `json:"cpuPercent"` // of all the engine's CPUs, 0–100
	MemUsed    uint64    `json:"memUsed"`    // the containers' working sets
	MemTotal   uint64    `json:"memTotal"`   // the engine's memory
	DiskUsed   uint64    `json:"diskUsed"`   // images, containers, volumes, build cache
	// DiskTotal is the size of the filesystem holding Docker's data, when
	// the node can see it (not when the engine runs in a VM); else 0.
	DiskTotal  uint64  `json:"diskTotal,omitempty"`
	NetRx      float64 `json:"netRx"` // bytes/s into containers
	NetTx      float64 `json:"netTx"` // bytes/s out of containers
	Containers int     `json:"containers"`
	// Workloads are the running services among them, each with its share
	// (feature containerStats; absent from older nodes). An agent lists
	// only the caller's own, in the caller's names.
	Workloads []WorkloadStats `json:"workloads,omitempty"`
	// Release is what the agent's release channel offered at its last
	// check (feature updateNow); nil when it has none or hasn't checked.
	Release *ReleaseStatus `json:"release,omitempty"`
	// Platform is what the node runs on; nil from an older node.
	Platform *Platform `json:"platform,omitempty"`
	// Reach is where this node listens, as host:port addresses a laptop
	// may dial, best first: DISPLACER_AGENT_ADVERTISE, else its network
	// interfaces' addresses. A laptop whose saved address stopped
	// answering tries these. Nil from an older node, and from one that
	// listens nowhere.
	Reach []string `json:"reach,omitempty"`
}

// ReleaseStatus is what an agent's release channel offered at its last
// check (MachineStats.Release, feature updateNow).
type ReleaseStatus struct {
	Offered string    `json:"offered,omitempty"` // "" when the check failed
	Newer   bool      `json:"newer,omitempty"`   // the agent would take it on its own
	Checked time.Time `json:"checked"`
	Error   string    `json:"error,omitempty"` // why the last check failed
}

// WorkloadStats is one running service's part of a machine's stats.
type WorkloadStats struct {
	Project string `json:"project"` // its instance ID, as the caller names it
	Service string `json:"service"`
	// CPU is the CPUs it kept busy since the last sample: 0.5 is half of
	// one CPU. It is 0 on its first sample.
	CPU     float64 `json:"cpu"`
	MemUsed uint64  `json:"memUsed"` // its working set
}

// Traffic is what a node's proxies carried from one service to another
// (MTraffic's result, one per pair). Counters are totals since the node
// started; a smaller number than last time means it restarted.
type Traffic struct {
	Source   string `json:"source"`   // the calling service; "" when it couldn't be told
	Target   string `json:"target"`   // the service the proxy stands in for
	Conns    uint64 `json:"conns"`    // connections opened
	Active   int64  `json:"active"`   // connections open now
	BytesOut uint64 `json:"bytesOut"` // source → target
	BytesIn  uint64 `json:"bytesIn"`  // target → source
}

// Platform is what a node runs on (MachineStats.Platform), so the app can
// show where a machine is: its engine and, when the node can tell, the
// cloud it's in. An older agent leaves it out, and the app shows a plain
// server.
type Platform struct {
	Engine string `json:"engine,omitempty"` // "docker", "kubernetes"
	// Provider is the cloud, by its host mark's key ("digitalocean",
	// "aws", "googlecloud", "hetzner", …); "" when the node can't tell.
	Provider string `json:"provider,omitempty"`
	// VM says the node is a virtual machine, as far as it can tell.
	VM bool `json:"vm,omitempty"`
}
