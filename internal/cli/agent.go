package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"displacer.sh/displacer/internal/agentlog"
	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/dockerapi"
	"displacer.sh/displacer/internal/dockerengine"
	"displacer.sh/displacer/internal/engine"
	"displacer.sh/displacer/internal/kube"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/registry"
	"displacer.sh/displacer/internal/selfupdate"
	"displacer.sh/displacer/internal/statefile"
	"displacer.sh/displacer/internal/version"
)

// pruneImagesEvery is how often an agent checks its warmed images against
// the cache's budget, besides after each warming pull.
const pruneImagesEvery = time.Hour

// agentOpts are `displacer agent`'s flags, and the log runAgent keeps.
type agentOpts struct {
	listen, name, stateDir, hub, hubToken string
	// Enrolling through a control plane (agentmachine.go).
	join, team, control, controlFP string
	logs                           *agentlog.Store // its own log, for machine logs (runAgent)
}

func newAgentCmd(e *env) *cobra.Command {
	var o agentOpts
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Run the agent on a server",
		Long: `Run the agent next to this machine's Docker Engine, or inside a Kubernetes
cluster with DISPLACER_AGENT_ENGINE=kubernetes. A team's devices run
services through it once it is one of the team's machines.

A new agent prints a one-time join code and six words. Add it from an
admin's laptop with displacer machine add, and check the words match. Or
enroll it through the team's control plane with a one-time code an admin
made for it:

  displacer agent --name NAME --join CODE --team TEAM --control HOST:PORT --control-fp FINGERPRINT

It listens on --listen, joins a hub with --hub, or both. Behind NAT with no
open port:

  displacer agent --listen "" --hub hub.example.com:7443 --hub-token TOKEN`,
		Args: cobra.NoArgs,
		PreRun: func(cmd *cobra.Command, _ []string) {
			defaultString(cmd, "listen", &o.listen, e.cfg.Agent.Listen)
			defaultString(cmd, "name", &o.name, e.cfg.Agent.Name)
			defaultString(cmd, "state", &o.stateDir, e.cfg.Agent.StateDir)
			defaultString(cmd, "hub", &o.hub, e.cfg.Agent.Hub)
			defaultString(cmd, "hub-token", &o.hubToken, e.cfg.Agent.HubToken)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAgent(cmd.Context(), e, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.listen, "listen", "", `address to listen on, none (or "") for no listener (default $DISPLACER_AGENT_LISTEN or :7443)`)
	f.StringVar(&o.name, "name", "", "this node's name (default $DISPLACER_AGENT_NAME or the hostname)")
	f.StringVar(&o.stateDir, "state", "", "directory for the agent's keys and team (default $DISPLACER_AGENT_STATE)")
	f.StringVar(&o.hub, "hub", "", "hub to join, HOST:PORT (default $DISPLACER_HUB)")
	f.StringVar(&o.hubToken, "hub-token", "", "the hub's token (default $DISPLACER_HUB_TOKEN)")
	f.StringVar(&o.join, "join", "", "enroll through a control plane with this one-time code (TEAM:CODE, or with --team)")
	f.StringVar(&o.team, "team", "", "the team to join with --join")
	f.StringVar(&o.control, "control", "", "the control plane to enroll through: HOST:PORT, or hub:NAME through --hub")
	f.StringVar(&o.controlFP, "control-fp", "", "the control plane's certificate fingerprint")
	cmd.AddCommand(newAgentUpdateCmd(e))
	return cmd
}

// defaultString sets *v to def unless the flag was given. It's how a flag
// defaults from a setting: settings load after flags are declared, so
// their defaults can't go in the declaration, and commands call this from
// their PreRun.
func defaultString(cmd *cobra.Command, flag string, v *string, def string) {
	if !cmd.Flags().Changed(flag) {
		*v = def
	}
}

// runAgent runs the node agent on a container server until ctx ends, or
// until it installs an update or rolls one back (errRestart). It first
// counts this start against an update on trial (selfupdate.Startup).
func runAgent(ctx context.Context, e *env, o agentOpts) error {
	e, logs := keepAgentLog(e, o.stateDir)
	defer func() { _ = logs.Close() }()
	o.logs = logs
	trial, err := selfupdate.Startup(o.stateDir, version.Version, e.log)
	if errors.Is(err, selfupdate.ErrRolledBack) {
		e.log.Error("update: exiting so the old build starts", "err", err)
		return errRestart
	}
	if err != nil {
		e.log.Warn("update: read the update state", "err", err)
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	restart := func() { stop(errRestart) }
	up := startUpdates(ctx, e, "agent", o.stateDir, holdReason(e), &wg, restart)
	if e.cfg.Agent.Engine != "kubernetes" {
		restartWhenReplaced(ctx, e, "agent", &wg, restart)
	}
	err = serveAgent(ctx, e, o, up, func() { confirmUpdate(ctx, e, trial, &wg) })
	if errors.Is(context.Cause(ctx), errRestart) {
		return errRestart
	}
	return err
}

// agentLimits is the per-owner limits the settings give.
func agentLimits(a config.Agent) node.Limits {
	return node.Limits{Memory: int64(a.OwnerMemory), NanoCPUs: int64(a.OwnerCPUs * 1e9), Containers: a.OwnerContainers,
		ServiceMemory: int64(a.ServiceMemory), ServiceNanoCPUs: int64(a.ServiceCPUs * 1e9)}
}

// joinHub joins the hub, retrying until it answers or ctx ends, and pins
// its certificate on first use in hub.json in the state directory. A pin
// for another address or token is a different hub, pinned afresh. A
// fingerprint in the settings (DISPLACER_HUB_FINGERPRINT) is pinned
// from the start, over whatever the file holds.
func joinHub(ctx context.Context, e *env, m *mesh.Mesh, o agentOpts) {
	pinPath := filepath.Join(o.stateDir, "hub.json")
	var spec mesh.HubSpec
	if _, err := statefile.V1.Load(pinPath, &spec); err != nil {
		e.log.Warn("read hub pin", "err", err)
		spec = mesh.HubSpec{}
	}
	want := e.cfg.Agent.HubFingerprint
	if spec.Addr != o.hub || spec.Token != o.hubToken || want != "" && spec.Fingerprint != want {
		spec = mesh.HubSpec{Addr: o.hub, Token: o.hubToken, Fingerprint: want}
	}
	for backoff := time.Second; ctx.Err() == nil; backoff = min(backoff*2, 30*time.Second) {
		joined, err := m.JoinHub(ctx, spec)
		if err == nil {
			if joined != spec {
				if err := statefile.V1.Save(pinPath, joined, 0o600); err != nil {
					e.log.Warn("save hub pin", "err", err)
				}
				e.log.Info("joined hub; pinned its certificate", "hub", joined.Name, "fingerprint", joined.Fingerprint)
			}
			return
		}
		e.log.Warn("join hub failed", "hub", o.hub, "err", err, "retry_in", backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
		}
	}
}

// agentRegistry is the agent's own registry logins: DISPLACER_REGISTRY_CONFIG's
// docker config, or none.
func agentRegistry(dir string) func(string) (registry.Login, error) {
	if dir == "" {
		return nil
	}
	return registry.DockerConfig{Dir: dir}.Login
}

// agentEngine is what runs services on this agent: the Docker Engine, or
// the cluster it runs in.
// cluster names it in the keep tags it puts on team builds.
func agentEngine(ctx context.Context, cfg config.Config, stateDir, cluster string) (engine.Engine, error) {
	if cfg.Agent.Engine == "kubernetes" {
		k, err := kube.New(kube.Options{Kubeconfig: cfg.Agent.Kubeconfig, AgentAddr: cfg.Agent.PodAddr, Namespace: cfg.Agent.Namespace,
			HelperImage: cfg.Runtime.ProxyImage, VolumeSize: cfg.Agent.VolumeSize, StorageClass: cfg.Agent.StorageClass,
			BuildKit: cfg.Agent.BuildKit, PushRegistry: cfg.Agent.PushRegistry, PullRegistry: cfg.Agent.PullRegistry,
			InsecureRegistry: cfg.Agent.InsecureRegistry, Replaced: filepath.Join(stateDir, "replaced-builds.json"), Cluster: cluster})
		if err != nil {
			return nil, err
		}
		if err := k.Ping(ctx); err != nil {
			return nil, fmt.Errorf("kubernetes: %w", err)
		}
		if err := k.EnsureRegistryLogin(ctx, cfg.Agent.Registry, filepath.Join(stateDir, "registry-login")); err != nil {
			return nil, err
		}
		return k, nil
	}
	d, err := dockerapi.New(cfg.Docker.Host)
	if err != nil {
		return nil, err
	}
	if err := d.Ping(ctx); err != nil {
		return nil, fmt.Errorf("docker: %w", err)
	}
	return dockerengine.New(d, cfg.Runtime.ProxyImage), nil
}

// keepAgentLog is e with its logger also keeping each record, secrets
// masked, for people to read with machine logs: in memory, and in
// logs/ under the agent's state directory to outlast a restart.
func keepAgentLog(e *env, stateDir string) (*env, *agentlog.Store) {
	logs, err := agentlog.Open(agentlog.Options{Dir: filepath.Join(stateDir, "logs")})
	ke := *e
	ke.log = slog.New(logs.Handler(e.log.Handler()))
	if err != nil {
		ke.log.Warn("agent log: keeping it in memory only", "err", err)
	}
	return &ke, logs
}
