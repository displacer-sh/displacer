package node

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/registry"
	"displacer.sh/displacer/internal/team"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// The labels on every workload and scope a runtime makes.
const (
	// LabelProject is the project, scoped to its owner on an owned
	// runtime.
	LabelProject = "io.displacer.project"
	// LabelNode is the name of the node that made it.
	LabelNode = "io.displacer.node"
	// LabelService is the compose service it runs or stands in for.
	LabelService = "io.displacer.service"
	// LabelRole is "service" or "proxy".
	LabelRole = "io.displacer.role"
)

// PeerDialer opens a connection to a service on a named peer node. owner
// is whose project it is when this runtime is owned, and "" otherwise.
type PeerDialer func(ctx context.Context, peer, owner, project, service string, port int) (net.Conn, error)

// Options are a runtime's settings from the configuration.
type Options struct {
	ReadyTimeout time.Duration // how long a started container may take to be ready
	ProxyImage   string        // image for proxy containers; needs sh and socat
	// Session returns the link to a named node, waiting briefly for it.
	// A node sends volumes over it (volumes.go); nil means it can't.
	Session func(ctx context.Context, node string) (*tunnel.Peer, error)
	// Owned keeps the projects of each controller that pairs with this
	// node apart (owner.go): an agent's runtime is owned, a laptop's isn't.
	Owned bool
	// Images is the budget for images pulled for warming (images.go).
	Images ImageCache
	// IdleSleep stops a service container nothing has used for this long
	// (sleep.go); 0 never does.
	IdleSleep time.Duration
	// Limits cap each owner's containers on an owned runtime (limits.go).
	Limits Limits
	// Teams is the agent's shared servers and team bases (shared.go,
	// teambase.go); nil on a laptop, which shares nothing.
	Teams *team.Store
	// SharedConnLimit caps each member role's connections to a shared
	// server; 0 is DefaultSharedConnLimit.
	SharedConnLimit int
	// OwnerOf is whose a stream from p is when p is a person's device:
	// their owner ID, 12 hex digits. "" means another machine, which names
	// the owner per stream. nil: p.Auth.Owner (tunnel.OwnerID of a
	// controller's certificate), as before teams.
	OwnerOf func(p *tunnel.Peer) string
	// Authorize is asked before each thing a person does here (authorize.go);
	// an error refuses it and is what they are told. Streams from other
	// machines aren't asked. nil allows everything, as before teams.
	Authorize func(ctx context.Context, p *tunnel.Peer, op Op) error
	// Secrets opens environment env's values for owner's container (env.go).
	// Its errors must not carry values. nil: a spec naming an environment
	// is refused.
	Secrets func(ctx context.Context, owner, env string) (map[string]string, error)
	// Registry is this machine's own registry logins (a docker config),
	// for whoever pulls here. nil means it has none.
	Registry func(ref string) (registry.Login, error)
	// TeamLogins is the team's registry environments, each only for people
	// the policy lets run in it (pull.go). nil means the team has none.
	TeamLogins func(ctx context.Context) ([]registry.TeamLogin, error)
	// PrivateImages is the file listing the images this node pulled with
	// a login, which only someone who can reach them may use (pull.go).
	// "" keeps the list in memory only.
	PrivateImages string
	// Update runs an update a person asked for (update.go). After the
	// reply is written the runtime calls the func it returned, if any: an
	// agent that installed a build restarts into it there. nil: this node
	// has no release channel.
	Update func(ctx context.Context, p wire.UpdateParams) (wire.UpdateResult, func(), error)
	// Release is what this node's release channel offered at its last
	// check, for its stats; nil, or a nil result, for none.
	Release func() *wire.ReleaseStatus
	// AgentLogs sends this node's own log records that p asks for to emit
	// (agentlogs.go), returning when the backlog is sent, or with Follow
	// when ctx ends. nil: this node keeps none.
	AgentLogs func(ctx context.Context, p wire.AgentLogsParams, emit func(wire.LogRecord) error) error
	// UDPBuffer is the receive buffer this node's hole-punching socket
	// got, for a bench (bench.go); nil or 0 when it can't tell.
	UDPBuffer func() int
	// Reach is where laptops may dial this node now
	// (wire.MachineStats.Reach), asked on each stats sample since a
	// machine's addresses change; nil, or nil from it, for a node that
	// listens nowhere.
	Reach func() []string
	// Log is the operator's log. nil means slog.Default().
	Log *slog.Logger
}

// Runtime is one node: the services and proxies it runs on its engine, and
// the books it keeps about them. Its methods are safe for concurrent use.
type Runtime struct {
	Engine engine.Engine // what runs its workloads
	Name   string        // this node's name; part of every resource name
	// Peers reaches services on other nodes, for proxies here.
	Peers PeerDialer
	opts  Options

	mu      sync.Mutex
	proxies map[string]*proxy // key: project/service

	stats    sampler       // machine stats (stats.go)
	traffic  trafficBook   // what the proxies carry (traffic.go)
	tickets  ticketBook    // volumes this node expects (volumes.go)
	warm     warmBook      // images pulled for warming (images.go)
	private  privateBook   // images pulled with a login (pull.go)
	ecr      *registry.ECR // ECR passwords for team ECR logins (pull.go)
	sleep    sleepBook     // idle sleep (sleep.go)
	limitMu  sync.Mutex    // held from checking an owner's limits to starting (limits.go)
	sharedMu sync.Mutex    // one shared-server change at a time (shared.go)
	streams  streamBook    // open streams, by device and person (streams.go)
	turns    turnBook      // which replica takes the next stream (replicas.go)
}

// New is a runtime named name on engine d. It starts nothing: the caller
// runs the loops it wants (SleepIdleEvery, PruneImagesEvery) and serves
// Handler.
func New(d engine.Engine, name string, peers PeerDialer, opts Options) *Runtime {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	return &Runtime{Engine: d, Name: name, Peers: peers, opts: opts, proxies: map[string]*proxy{}, ecr: registry.NewECR()}
}

// StateAsleep is a service container's state while it sleeps: stopped
// (by idle sleep, or by hand), and started by the next stream to it.
const StateAsleep = "asleep"

// asleep reports whether a container in state is a sleeping service: one
// that restarts unless stopped, so an exited one was stopped.
func asleep(role string, state engine.State) bool {
	return role == "service" && state == engine.StateExited
}

// netName is the name of a project's scope on this node.
func (r *Runtime) netName(project string) string { return "dx_" + project + "_" + r.Name }

// containerName is the name of a service's workload, or of its stand-in
// when role is "proxy".
func (r *Runtime) containerName(project, service, role string) string {
	n := "dx_" + project + "_" + r.Name + "_" + service
	if role == "proxy" {
		n += "_proxy"
	}
	return n
}

// labels are a workload's labels, with LabelOwner on an owned runtime.
func (r *Runtime) labels(project, service, role string) map[string]string {
	l := map[string]string{LabelProject: project, LabelNode: r.Name, LabelService: service, LabelRole: role}
	if o, _ := r.unscope(project); o != "" {
		l[LabelOwner] = o
	}
	return l
}

// ensureNetwork creates the project's scope and reports where proxy
// listeners should bind and what address stand-ins should dial.
func (r *Runtime) ensureNetwork(ctx context.Context, project string) (listenHost, targetHost string, err error) {
	sc, err := r.Engine.EnsureScope(ctx, r.netName(project), map[string]string{LabelProject: project, LabelNode: r.Name})
	return sc.ListenHost, sc.TargetHost, err
}

// Status reports a project's containers on this node, with the team's
// shared servers and base standing in for the member's own. A job, or a
// service that runs once (restart no or on-failure), that exited 0 is
// StateDone, and a service stopped while it sleeps is StateAsleep. Other
// ones that run once, running or failed, keep the engine's words.
func (r *Runtime) Status(ctx context.Context, project string) ([]wire.ContainerState, error) {
	cs, err := r.Engine.List(ctx, LabelProject+"="+project, LabelNode+"="+r.Name)
	if err != nil {
		return nil, err
	}
	out := append(r.sharedStatus(ctx, project), r.teamBaseStatus(ctx, project)...)
	sets := map[string]*setRow{}
	for _, c := range cs {
		st := wire.ContainerState{
			Service: c.Labels[LabelService], Role: c.Labels[LabelRole],
			State: string(c.State), Status: c.Status, Image: c.Image,
			Fingerprint: c.Labels[LabelFingerprint], LabelSchema: engine.SchemaOf(c.Labels),
		}
		if st.Role == "service" {
			st.Ports = labelPorts(c.Labels)
		}
		switch {
		case finished(c):
			st.State, st.Status = StateDone, "done "+strings.TrimPrefix(c.Status, "Exited (0) ")
		case runsOnce(c.Labels):
		case asleep(st.Role, c.State):
			st.State, st.Status = StateAsleep, StateAsleep
		}
		if st.Role == "service" && replicasIn(c.Labels) > 1 {
			out = addReplica(out, sets, st, c)
			continue
		}
		out = append(out, st)
	}
	return out, nil
}

// setRow is where a service's replicas' one status row is in a status,
// and how the container it shows ranks (rankRow).
type setRow struct {
	at, rank int
}

// rankRow orders a set's containers for its status row, lowest shown: a
// running one before one that isn't, then the first replica before the
// rest.
func rankRow(c engine.Workload) int {
	rank := replicaIn(c.Labels)
	if c.State != engine.StateRunning {
		rank += 1 << 20
	}
	return rank
}

// addReplica folds one replica's row st, of container c, into its set's
// one row in out, adding it if it's the set's first seen: the row shows
// the best-ranked container, how many replicas the set runs, and how
// many are ready.
func addReplica(out []wire.ContainerState, sets map[string]*setRow, st wire.ContainerState, c engine.Workload) []wire.ContainerState {
	st.Replicas = replicasIn(c.Labels)
	ready := 0
	if listedReady(c) {
		ready = 1
	}
	set := sets[st.Service]
	if set == nil {
		st.Ready = ready
		sets[st.Service] = &setRow{at: len(out), rank: rankRow(c)}
		return append(out, st)
	}
	row := &out[set.at]
	if r := rankRow(c); r < set.rank {
		st.Ready = row.Ready
		*row, set.rank = st, r
	}
	row.Ready += ready
	return out
}

// Teardown removes every container, listener and the network of a project
// on this node. A joined project leaves the team's base. The team's shared
// servers are detached first, while the network they're attached to still
// exists.
func (r *Runtime) Teardown(ctx context.Context, project string) error {
	r.mu.Lock()
	for k, px := range r.proxies {
		if strings.HasPrefix(k, project+"/") {
			px.close()
			delete(r.proxies, k)
		}
	}
	r.mu.Unlock()
	r.traffic.forget(project)
	r.teardownShared(ctx, project)
	if r.opts.Teams != nil {
		if _, err := r.opts.Teams.UnbindBase(project); err != nil {
			r.opts.Log.Warn("leave team base", "project", project, "err", err)
		}
	}
	cs, err := r.Engine.List(ctx, LabelProject+"="+project, LabelNode+"="+r.Name)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(cs))
	for _, c := range cs {
		ids = append(ids, c.ID)
	}
	r.stopGracefully(ctx, ids...)
	var errs []error
	for _, id := range ids {
		errs = append(errs, r.Engine.Remove(ctx, id))
	}
	errs = append(errs, r.Engine.RemoveScope(ctx, r.netName(project)))
	return errors.Join(errs...)
}

// Caps is what this node's engine can do.
func (r *Runtime) Caps() wire.Caps {
	c := r.Engine.Caps()
	return wire.Caps{Engine: r.Engine.Kind(), BindMounts: c.BindMounts, Build: c.Build,
		LocalImages: c.LocalImages, VolumeMoves: c.VolumeMoves, SizedVolumes: c.SizedVolumes,
		Unsupported: c.Unsupported, SyncedSource: c.SyncedSource}
}
