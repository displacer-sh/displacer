package cli

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"sync"

	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/gitcheckout"
	"displacer.sh/displacer/internal/machine"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/team"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/version"
)

// serveAgent runs the agent until ctx ends. It calls ready once it's
// serving. up answers the updates people ask for; it's nil with no
// channel. A --listen of none, as DISPLACER_AGENT_LISTEN=none can say,
// means no listener. The team's shared servers on this agent belong to
// the team this machine is in.
func serveAgent(ctx context.Context, e *env, o agentOpts, up *selfUpdates, ready func()) error {
	if o.listen == "none" {
		o.listen = ""
	}
	if o.listen == "" && o.hub == "" {
		return fmt.Errorf("an agent needs --listen, --hub or both, or nothing can reach it")
	}
	if err := checkJoinFlags(&o); err != nil {
		return err
	}
	id, err := tunnel.LoadOrCreateIdentity(o.stateDir)
	if err != nil {
		return err
	}
	mach, err := openMachine(e, o, id)
	if err != nil {
		return err
	}
	defer mach.Close()
	eng, err := agentEngine(ctx, e.cfg, o.stateDir, id.Fingerprint[:12])
	if err != nil {
		return err
	}
	teams, err := team.Open(o.stateDir, func() string { return team.Slug(mach.Team(), mach.FoundingName()) })
	if err != nil {
		return err
	}
	var m *mesh.Mesh
	repos := agentCheckouts(e, o, mach)
	rpcs := map[string]mesh.RPC{}
	for name, r := range mach.RPCs() {
		rpcs[name] = r
	}
	names := openReachedNames(o.stateDir, e.log)
	rt := agentRuntime(e, o, eng, mach, teams, up, names, &m)
	// Only the team admits people: a token proves only the join code.
	m = mesh.New(ctx, mesh.Config{Name: o.name, Identity: id, Role: mesh.RoleAgent, Token: mach.JoinCode(),
		Handler: rt.Handler(), RPCs: rpcs, TeamAuth: mach.TeamAuth, TokenAuth: mach.TokenAuth,
		PeerCheck: mach.PeerCheck, PeerCred: mach.PeerCred, ReachedAs: names.add, Log: e.log})
	defer m.Close()
	var wg sync.WaitGroup
	defer wg.Wait()
	pctx, stopLoops := context.WithCancel(ctx)
	defer stopLoops()
	if err := startAgentLoops(pctx, &wg, e, o, id, mach, m, rt, repos); err != nil {
		return err
	}
	announceAgent(e, o, id, mach)
	if o.listen == "" {
		ready()
		<-ctx.Done()
		return nil
	}
	ln, err := net.Listen("tcp", o.listen)
	if err != nil {
		return err
	}
	ready()
	return m.Listen(ctx, ln)
}

// agentRuntime is the node runtime that runs this agent's services on eng.
// It reports where laptops may reach it from names and the interfaces.
// Its containers are owned per person, since several people's laptops may
// share the agent. *m is the agent's mesh, set once the runtime's handler
// is in it: the runtime reaches other nodes and their sessions through it.
func agentRuntime(e *env, o agentOpts, eng engine.Engine, mach *machine.Machine, teams *team.Store, up *selfUpdates,
	names *reachedNames, m **mesh.Mesh) *node.Runtime {
	update, release := up.hooks(mach.MinBuild)
	a := e.cfg.Agent
	dial := func(ctx context.Context, peer, owner, project, service string, port int) (net.Conn, error) {
		return (*m).Dial(ctx, peer, owner, project, service, port)
	}
	return node.New(eng, o.name, dial, node.Options{ReadyTimeout: e.cfg.Runtime.ReadyTimeout, ProxyImage: e.cfg.Runtime.ProxyImage, Log: e.log,
		Owned: true, Teams: teams, SharedConnLimit: a.SharedConnLimit,
		Images: node.ImageCache{Book: filepath.Join(o.stateDir, "warmed.json"),
			MaxSize: int64(a.ImageCacheSize), MaxAge: a.ImageCacheAge},
		IdleSleep: a.IdleSleep, Limits: agentLimits(a),
		Authorize: mach.Authorize, Secrets: mach.Secrets,
		Registry: agentRegistry(a.RegistryConfig), TeamLogins: mach.TeamLogins,
		PrivateImages: filepath.Join(o.stateDir, "private-images.json"), Update: update, Release: release, AgentLogs: o.logs.Serve,
		UDPBuffer: func() int { return (*m).UDPBuffer() },
		Reach:     func() []string { return reachAddrs(o.listen, a.Advertise, names.list(), interfaceAddrs()) },
		Session:   func(ctx context.Context, name string) (*tunnel.Peer, error) { return (*m).Session(ctx, name) }})
}

// startAgentLoops starts what the agent runs beside serving, under wg
// until ctx ends: joining the hub, the link to the control plane the
// machine enrolled through (its pushed records and sealed environments
// come over it), the machine's own checks, image pruning, idle sleep, and
// the checkouts of granted repos, whose tokens and pushes come from the
// hub. With --join, or a request a restart left waiting, it first enrolls
// the machine and waits for an admin to approve it.
func startAgentLoops(ctx context.Context, wg *sync.WaitGroup, e *env, o agentOpts, id *tunnel.Identity,
	mach *machine.Machine, m *mesh.Mesh, rt *node.Runtime, repos *gitcheckout.Manager) error {
	hubUp := make(chan struct{})
	if o.hub != "" {
		wg.Go(func() { joinHub(ctx, e, m, o); close(hubUp) })
	} else {
		close(hubUp)
	}
	if err := enrollMachine(ctx, o, mach, m, id, hubUp); err != nil {
		return err
	}
	if ci, ok := mach.Control(); ok {
		wg.Go(func() {
			if err := linkControl(ctx, m, ci, hubUp); err != nil && ctx.Err() == nil {
				e.log.Error("control plane link", "control", ci.Name, "err", err)
			}
		})
	}
	wg.Go(func() { mach.Run(ctx, machineEffects{rt: rt, m: m}, controlCaller(m, mach)) })
	wg.Go(func() { rt.PruneImagesEvery(ctx, pruneImagesEvery) })
	wg.Go(func() { rt.SleepIdleEvery(ctx) })
	if repos != nil {
		wg.Go(func() { repos.Run(ctx) })
	}
	return nil
}

// announceAgent logs the agent's start and prints who it is, how to add
// it to a team, and a note when no hub can reach it from away.
func announceAgent(e *env, o agentOpts, id *tunnel.Identity, mach *machine.Machine) {
	e.log.Info("displacer agent starting", "version", version.String(), "name", o.name, "listen", o.listen, "idle_sleep", e.cfg.Agent.IdleSleep,
		"hub", o.hub, "fingerprint", id.Fingerprint, "team", mach.Team())
	printMachine(o, id, mach)
	if o.hub == "" {
		const noHub = "this agent isn't on a hub: laptops can reach it only where its address resolves (its LAN). " +
			"To reach it from anywhere, set DISPLACER_HUB and DISPLACER_HUB_TOKEN (in /etc/displacer/agent.env under systemd) and restart it."
		fmt.Printf("Note: %s\n\n", noHub)
		e.log.Warn(noHub)
	}
}
