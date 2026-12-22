package wire

// Caps is what a node's engine can do (MCaps), so a placement fails
// before anything stops rather than halfway through a move.
type Caps struct {
	Engine      string `json:"engine"`      // "docker", "kubernetes"
	BindMounts  bool   `json:"bindMounts"`  // host paths in a service
	Build       bool   `json:"build"`       // builds from a context the laptop sends
	LocalImages bool   `json:"localImages"` // runs an image it built without a registry
	VolumeMoves bool   `json:"volumeMoves"` // named volumes copied in and out
	// Added with volume sizes: an older agent leaves it out, and refuses
	// an oversized volume only once its copy has begun.
	SizedVolumes bool `json:"sizedVolumes,omitempty"` // a volume's size is fixed when it's made
	// Unsupported is the compose attributes (RunOptions.Names) its engine
	// can't apply. Added with FeatRunOptions: a node without that feature
	// is refused every one of them anyway.
	Unsupported []string `json:"unsupported,omitempty"`
	// SyncedSource means it keeps a copy of a service's source for it
	// (OpSource), so a service that bind-mounts a directory of the
	// project can run there. Added with FeatSyncedSource.
	SyncedSource bool `json:"syncedSource,omitempty"`
}

// DockerCaps is what every node could do before nodes said: a Docker
// engine's.
var DockerCaps = Caps{Engine: "docker", BindMounts: true, Build: true, LocalImages: true, VolumeMoves: true}
