package wire

import (
	"encoding/json"
	"time"
)

// Stream ops, the first thing a Header says.
const (
	// OpDial connects the stream to a service's port; raw bytes follow.
	OpDial = "dial"
	// OpRPC calls Header.Method; one Response line answers.
	OpRPC = "rpc"
	// OpBuild sends a tar build context (BuildParams) for the node to
	// build; a Response line answers.
	OpBuild = "build"
	// OpRelay asks the receiving node to join the stream to one it opens
	// to Header.Node.
	OpRelay = "relay"
	// OpRelayed is how a relayed stream arrives at its target, with
	// Header.Node naming where it came from.
	OpRelayed = "relayed"
	// OpVolumeIn fills a volume from an archive (VolumeParams), framed (see
	// Frame) so a sender that fails part way is never taken as done. The sender
	// may be any linked node, but it must hold a ticket the receiver was
	// given (MVolumeExpect) for that volume from that node.
	OpVolumeIn = "volumeIn"
	// OpDBOut streams a pg_dump of one database (DBStream), framed, then a
	// Response line; OpDBIn restores a framed dump into a fresh database
	// (DBStream), keeping what was there aside, then answers DBRestored.
	// Added with teams' opt-out: an older agent answers "unknown op".
	OpDBOut = "dbOut"
	OpDBIn  = "dbIn"
)

// RPC methods. The comment beside each gives its params and result where
// they aren't obvious from the name.
const (
	MRunService    = "runService"    // ServiceSpec: run a real service container
	MRemoveService = "removeService" // Ref: remove a service container
	MRunProxy      = "runProxy"      // ProxySpec: stand in for a service that runs elsewhere
	MRemoveProxy   = "removeProxy"   // Ref: remove a stand-in
	MStatus        = "status"        // Ref -> []ContainerState
	MTeardown      = "teardown"      // Ref: remove a project's containers
	MLogs          = "logs"          // Ref: a service's container output
	MExec          = "exec"          // ExecParams -> ExecResult: run a command in a service's real container
	// Added after the first release: an older agent answers these with
	// "unknown method", which callers take to mean "no numbers".
	MStats   = "stats"   // the node's Docker engine: CPU, memory, disk, network
	MTraffic = "traffic" // a project's proxy counters on the node
	// Moving volumes: an older agent answers "unknown method", and a move
	// that needs them stops before anything is stopped.
	MVolumes      = "volumes"      // VolumesParams -> VolumesInfo
	MVolumeExpect = "volumeExpect" // VolumeTransfer: accept one volumeIn from a peer
	MVolumeSend   = "volumeSend"   // VolumeTransfer -> VolumeCopied: send a volume to a peer
	MRemoveVolume = "removeVolume" // VolumeParams
	MEnsureImage  = "ensureImage"  // ImageParams: pull an image if it is missing
	// Added with going home: an older agent answers "unknown method".
	MRenameVolume = "renameVolume" // VolumeRename: keep a volume under another name
	// Added with warming images: an older agent answers "unknown method",
	// and the laptop stops warming it until it is redeployed.
	MWarmImage = "warmImage" // ImageParams -> ImageWarmed: pull a registry image ahead of a move
	// Added with teams: an older agent answers "unknown method", and the
	// service runs as the owner's own.
	MTeamInfo       = "teamInfo"       // {} -> TeamInfo: the machine's team, which its people are on
	MUseShared      = "useShared"      // SharedParams -> SharedServer: use the team's server for a service
	MSharedDatabase = "sharedDatabase" // SharedDatabaseParams -> SharedDatabase: a worktree's database on it
	// Added with engines: an older agent answers "unknown method", which
	// means DockerCaps.
	MCaps = "caps" // {} -> Caps: what the node's engine can do
	// Added with starting services together: an older agent answers
	// "unknown method", and is never sent ServiceSpec.NoWait either.
	MWaitService = "waitService" // Ref: wait until a started service is ready, or a job has finished
	// Added with host networking (FeatNetworkMode): an older agent answers
	// "unknown method", and is never sent a host-networked service either.
	MHostPorts = "hostPorts" // HostPortsParams -> HostPorts: which of a host-networked service's ports are taken

	// Mesh methods, handled by the mesh rather than the runtime.
	MIntroduce = "introduce" // a laptop tells an agent about another agent
	MP2P       = "p2p"       // P2PParams -> P2PParams: ICE credentials and candidates; QUIC then runs over the pair
	// MICE is the WebRTC offer of builds before hole punching moved to
	// QUIC. Such a node is answered with an error that names the build
	// mismatch, and the link stays relayed.
	MICE = "ice"
)

// DialTimeout bounds a dial that reached its node: the far end may be
// waking a sleeping service, and holds the stream until it is ready.
const DialTimeout = 3 * time.Minute

// Header is the first line of every stream on a link. Op says what the
// stream is, and the other fields say what it's for.
type Header struct {
	Op      string `json:"op"`
	Project string `json:"project,omitempty"`
	Service string `json:"service,omitempty"`
	Port    int    `json:"port,omitempty"`
	Node    string `json:"node,omitempty"` // relay: target; relayed: origin
	// Owner is whose project a dial is for when an agent dials another
	// agent, as services of one owner reach each other across servers. A
	// controller never needs it: an agent knows a controller's owner from
	// its certificate.
	Owner string `json:"owner,omitempty"`
	// Replica, on a dial, is the one of a service's replicas to reach,
	// from 1: the host port compose gives that replica. 0 is whichever is
	// ready next. An agent without FeatReplicas runs one and ignores it.
	Replica int             `json:"replica,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response answers an RPC and ends a build or a volume transfer. Error is
// set when it failed, and Result holds the method's result as JSON.
type Response struct {
	Error  string          `json:"error,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

// Hello is the first line a dialing node sends; HelloReply is the answer.
// A node that knows the other's token proves it (Proof, both ways) rather
// than sending it, through the tunnel package's proofs. Token is only read,
// from older clients. Both carry the sender's Version inline (build, proto,
// minProto, features); a node from before versions sends none
// (Version.Legacy).
type Hello struct {
	Version
	Token string `json:"token,omitempty"`
	Proof string `json:"proof,omitempty"`
	Node  string `json:"node"`
	// Cred is a team credential (a trust.Cert, as JSON): who this node is
	// in its team. It is bound to the client's TLS certificate, so it is
	// worthless on another connection. The tunnel passes it through.
	Cred json.RawMessage `json:"cred,omitempty"`
}

// HelloReply is the answer to a Hello: the server's name and Version, or
// the Error that refused the link.
type HelloReply struct {
	Version
	Node  string `json:"node,omitempty"`
	Error string `json:"error,omitempty"`
	STUN  string `json:"stun,omitempty"`  // hubs: the UDP port of their STUN responder
	Proof string `json:"proof,omitempty"` // the server knows the token too
}

// Intro introduces one agent to another (MIntroduce).
type Intro struct {
	Name        string   `json:"name"`
	Fingerprint string   `json:"fingerprint"`
	Addrs       []string `json:"addrs,omitempty"`  // where it listens, if anywhere
	Initiator   bool     `json:"initiator"`        // whether the receiver opens the link
	Relays      []string `json:"relays,omitempty"` // nodes both are connected to
}

// P2PParams is one side of a hole-punching attempt (MP2P): its ICE
// credentials and every candidate it gathered.
type P2PParams struct {
	Ufrag      string   `json:"ufrag"`
	Pwd        string   `json:"pwd"`
	Candidates []string `json:"candidates"`
}
