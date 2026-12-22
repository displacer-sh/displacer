package wire

import "slices"

// A feature is a method, op or field added to the wire after the first
// build: a node lists the ones it has in its handshake (Version.Features),
// and a caller checks the other node has one before it relies on it. A
// new method, op or field whose absence changes what happens comes with a
// new feature here.
type Feature struct {
	Name  string
	Proto int    // the protocol level it's part of
	Since string // the release that added it, for "needs displacer X or newer"
	// About is what the feature does, for "can't ...": "move volumes".
	About string
	// Shown says how a legacy node (one that sends no version) can be shown
	// to have the feature: ShownByCaps if it answers MCaps (every feature
	// older than caps), "" if only trying it tells.
	Shown string
}

// FirstRelease is the first numbered release: every node that sends a
// version has each feature it names.
const FirstRelease = "0.1.0"

// ShownByCaps marks a feature every node that answers MCaps has.
const ShownByCaps = "caps"

// Feature names.
const (
	FeatStats          = "stats"          // MStats
	FeatTraffic        = "traffic"        // MTraffic
	FeatVolumeMoves    = "volumeMoves"    // MVolumes, MVolumeExpect, MVolumeSend, MRemoveVolume, MEnsureImage, OpVolumeIn
	FeatRenameVolume   = "renameVolume"   // MRenameVolume
	FeatWarmImage      = "warmImage"      // MWarmImage
	FeatTeams          = "teams"          // MTeamInfo, MUseShared, MSharedDatabase
	FeatTeamBase       = "teamBase"       // MTeamBase
	FeatDBStreams      = "dbStreams"      // OpDBOut, OpDBIn
	FeatCaps           = "caps"           // MCaps
	FeatForgetBuilds   = "forgetBuilds"   // MForgetBuilds
	FeatSizedVolumes   = "sizedVolumes"   // Caps.SizedVolumes
	FeatVolumeSizes    = "volumeSizes"    // ServiceSpec.VolumeRequests, VolumeTransfer.Size and Data
	FeatJobs           = "jobs"           // ServiceSpec.Job
	FeatEnvironments   = "environments"   // ServiceSpec.Environment
	FeatIdleSleep      = "idleSleep"      // ServiceSpec.Sleep and DependsOn
	FeatLimits         = "limits"         // ServiceSpec.Memory and NanoCPUs
	FeatFingerprints   = "fingerprints"   // ServiceSpec.Fingerprint, ContainerState.Fingerprint
	FeatOverlays       = "overlays"       // ProxySpec.TargetProject
	FeatHoldProxies    = "holdProxies"    // ProxySpec.Hold
	FeatP2PQUIC        = "p2pQUIC"        // MP2P: hole punching with QUIC
	FeatRepos          = "repos"          // MRepoToken, MRepos, MRepoMoved
	FeatContainerStats = "containerStats" // MachineStats.Workloads
	FeatUpdateNow      = "updateNow"      // MUpdate, MachineStats.Release
	FeatAgentLogs      = "agentLogs"      // OpAgentLogs
	FeatHubNodeTokens  = "hubNodeTokens"  // MHubNodeToken: hubs
	FeatHubOpenTokens  = "hubOpenTokens"  // HubNodeTokenParams.Open: hubs
	FeatHubStatus      = "hubStatus"      // MHubStatus, MGitHubStatus: hubs
	FeatRunOptions     = "runOptions"     // ServiceSpec.Run, Caps.Unsupported
	FeatBuildArgs      = "buildArgs"      // BuildParams.Args and Target
	FeatNetworkOf      = "networkOf"      // ServiceSpec.NetworkOf
	FeatBench          = "bench"          // OpBench
	FeatVolumeZstd     = "volumeZstd"     // VolumeParams.Encoding, VolumeCopied.Wire
	FeatHubUpdate      = "hubUpdate"      // MHubUpdate, MHubRelease: hubs
	FeatAliases        = "aliases"        // ServiceSpec.Aliases, ProxySpec.Aliases
	FeatImagePorts     = "imagePorts"     // ContainerState.Ports
	FeatVolumeOptions  = "volumeOptions"  // ServiceSpec.VolumeOptions
	FeatSecretFiles    = "secretFiles"    // ServiceSpec.Secrets
	FeatWaitService    = "waitService"    // ServiceSpec.NoWait, MWaitService
	FeatHealthStart    = "healthStart"    // Healthcheck.StartPeriod and StartInterval
	FeatDependsConds   = "dependsConds"   // ServiceSpec.Conditions
	FeatReplicas       = "replicas"       // ServiceSpec.Replicas and ReplicaAliases, ContainerState.Replicas and Ready, Header.Replica
	FeatNetworkMode    = "networkMode"    // ServiceSpec.NetworkMode, MHostPorts
	FeatRestart        = "restart"        // ServiceSpec.Restart
	FeatHostAccess     = "hostAccess"     // the policy's host capability: who may run what reaches the machine
	FeatLinkQUIC       = "linkQUIC"       // OpPaths, a relayed stream that opens with PathsPreamble: one QUIC connection per link over relayed and direct paths
	FeatRun            = "run"            // OpRun
	FeatSyncedSource   = "syncedSource"   // OpSource, ServiceSpec.Sources, Caps.SyncedSource
)

// Features is every feature this build has, roughly in the order they
// were added.
var Features = []Feature{
	{FeatOverlays, 1, FirstRelease, "run a worktree's stand-ins for its base's services", ShownByCaps},
	{FeatStats, 1, FirstRelease, "report its machine's CPU, memory and disk", ShownByCaps},
	{FeatTraffic, 1, FirstRelease, "report its proxies' traffic", ShownByCaps},
	{FeatVolumeMoves, 1, FirstRelease, "move named volumes", ShownByCaps},
	{FeatHoldProxies, 1, FirstRelease, "hold connections while a service moves", ShownByCaps},
	{FeatRenameVolume, 1, FirstRelease, "keep an older copy of a volume when data comes home", ShownByCaps},
	{FeatWarmImage, 1, FirstRelease, "pull images ahead of a move", ShownByCaps},
	{FeatTeams, 1, FirstRelease, "share a team's servers", ShownByCaps},
	{FeatTeamBase, 1, FirstRelease, "run a team's base", ShownByCaps},
	{FeatFingerprints, 1, FirstRelease, "keep an unchanged service running across restarts", ShownByCaps},
	{FeatDBStreams, 1, FirstRelease, "copy databases in and out", ShownByCaps},
	{FeatIdleSleep, 1, FirstRelease, "sleep idle services (x-displacer.sleep)", ShownByCaps},
	{FeatLimits, 1, FirstRelease, "limit a service's memory and CPU", ShownByCaps},
	{FeatRepos, 1, FirstRelease, "fetch a team's repos through the hub's GitHub App", ""},
	{FeatP2PQUIC, 1, FirstRelease, "hole punch with QUIC", ""},
	{FeatEnvironments, 1, FirstRelease, "give a service its team environment's secrets", ShownByCaps},
	{FeatJobs, 1, FirstRelease, "run one-shot jobs", ShownByCaps},
	{FeatCaps, 1, FirstRelease, "say what its engine can do", ShownByCaps},
	{FeatForgetBuilds, 1, FirstRelease, "delete the builds of removed worktrees", ""},
	{FeatVolumeSizes, 1, FirstRelease, "size volumes (x-displacer.size)", ""},
	{FeatSizedVolumes, 1, FirstRelease, "say whether its volumes keep a fixed size", ""},
	{FeatContainerStats, 1, FirstRelease, "report each service's CPU and memory", ""},
	{FeatUpdateNow, 1, FirstRelease, "update itself when asked", ""},
	{FeatAgentLogs, 1, FirstRelease, "show its own log", ""},
	{FeatHubNodeTokens, 1, FirstRelease, "make one-time tokens for new servers (machine new)", ""},
	{FeatHubStatus, 1, "0.2.0", "report its links, relays and GitHub App to a control plane", ""},
	{FeatRunOptions, 1, "0.2.0", "run a service with compose's working_dir, cap_add, tmpfs and the like", ""},
	{FeatBuildArgs, 1, "0.2.0", "build with compose's build.args and build.target", ""},
	{FeatNetworkOf, 1, "0.2.0", "run a service in another's network (network_mode: service:X)", ""},
	{FeatBench, 1, "0.2.0", "measure the link to it (machine bench)", ""},
	{FeatVolumeZstd, 1, "0.2.0", "take volumes compressed", ""},
	{FeatHubUpdate, 1, "0.3.0", "update itself when asked (hub update)", ""},
	{FeatAliases, 1, "0.3.4", "answer to a service's container_name", ""},
	{FeatImagePorts, 1, "0.3.4", "reach a service on the ports its image exposes", ""},
	{FeatVolumeOptions, 1, "0.3.4", "make volumes with compose's driver and driver_opts", ""},
	{FeatSecretFiles, 1, "0.3.4", "run a service with compose file secrets", ""},
	{FeatWaitService, 1, "0.3.4", "start services together, waiting only where depends_on asks", ""},
	{FeatHealthStart, 1, "0.3.4", "give a healthcheck compose's start_period and start_interval", ""},
	{FeatDependsConds, 1, "0.3.4", "wake a sleeping service's dependencies only as far as depends_on asks", ""},
	{FeatReplicas, 1, "0.3.4", "run a service's deploy.replicas", ""},
	{FeatNetworkMode, 1, "0.3.4", "run a service with network_mode host or none", ""},
	{FeatRestart, 1, "0.3.4", "run a service with compose's restart policy", ""},
	{FeatHostAccess, 1, "0.3.4", "read a policy that grants host", ""},
	{FeatHubOpenTokens, 1, "0.4.0", "make one-time tokens for a teammate's laptop (invite)", ""},
	{FeatLinkQUIC, 1, "0.4.0", "keep a link's streams when it moves between relayed and direct paths", ""},
	{FeatRun, 1, "0.4.0", "run a command in a service and stream its output (displacer run)", ""},
	{FeatSyncedSource, 1, "0.4.0", "keep a copy of a service's source, so a service that bind-mounts it can run there", ""},
}

// LookupFeature returns the feature named name.
func LookupFeature(name string) (Feature, bool) {
	i := slices.IndexFunc(Features, func(f Feature) bool { return f.Name == name })
	if i < 0 {
		return Feature{}, false
	}
	return Features[i], true
}

// FeatureNames is every feature this build has, for the handshake.
func FeatureNames() []string {
	out := make([]string, 0, len(Features))
	for _, f := range Features {
		if f.Proto <= Proto {
			out = append(out, f.Name)
		}
	}
	return out
}

// LegacyShown is the features a legacy node can be shown to have: those
// every node that answers MCaps has, if it answered, and sizedVolumes if
// its answer says so. A node that didn't answer is shown to have none.
func LegacyShown(caps Caps, answered bool) []string {
	if !answered {
		return nil
	}
	var out []string
	for _, f := range Features {
		if f.Shown == ShownByCaps {
			out = append(out, f.Name)
		}
	}
	if caps.SizedVolumes {
		out = append(out, FeatSizedVolumes)
	}
	return out
}

// Lacks is this build's features a node doesn't have, in table order, by
// has: its own list, or a legacy node's shown features.
func Lacks(has func(string) bool) []string {
	var out []string
	for _, f := range Features {
		if !has(f.Name) {
			out = append(out, f.Name)
		}
	}
	return out
}
