package node

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// Op is one thing a person asks of this machine, for Options.Authorize.
type Op struct {
	Owner      string // the person's owner ID here (Options.OwnerOf)
	Device     string // the TLS fingerprint of the device asking
	Capability string // policy.Run, Logs, Exec, Ports or Deploy
	// Action is the wire op or RPC method asked for (wire.MRunService…),
	// so a policy can tell starting from stopping when both need run.
	Action  string
	Project string // the person's own name for the project, unscoped
	Service string // "" when the op is about the whole project
	// Env is the environment the op is about: the one a container is
	// started with, or the one it was started with (LabelEnv); "" for none.
	Env string
}

// LabelEnv is the environment a service container was started with: a
// name only, never a value.
const LabelEnv = "io.displacer.env"

// caller is the person a stream came from.
type caller struct {
	peer  *tunnel.Peer
	owner string
}

// callerKey is the context key for the caller.
type callerKey struct{}

// withCaller is ctx carrying c.
func withCaller(ctx context.Context, c caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// callerOf is the caller ctx carries, if any.
func callerOf(ctx context.Context) (caller, bool) {
	c, ok := ctx.Value(callerKey{}).(caller)
	return c, ok
}

// personOf is whose a stream from p is when p is a person's device: their
// owner ID (Options.OwnerOf), or "" for another machine, which names the
// owner per stream instead.
func (r *Runtime) personOf(p *tunnel.Peer) string {
	if r.opts.OwnerOf != nil {
		return r.opts.OwnerOf(p)
	}
	return ownerOf(p, "")
}

// allow asks Options.Authorize whether the person behind ctx may do
// capability (action) on project's service in env. Work with no person
// behind it (this machine's own, or another machine's under one forward
// per stream) is allowed, as is everything when Authorize is nil.
func (r *Runtime) allow(ctx context.Context, capability, action, project, service, env string) error {
	if r.opts.Authorize == nil {
		return nil
	}
	c, ok := callerOf(ctx)
	if !ok {
		return nil
	}
	return r.opts.Authorize(ctx, c.peer, Op{Owner: c.owner, Device: c.peer.Fingerprint, Capability: capability,
		Action: action, Project: project, Service: service, Env: env})
}

// allowOn is allow for an op on a service's existing container: its
// environment is the one the container was started with.
func (r *Runtime) allowOn(ctx context.Context, capability, action, project, service string) error {
	if r.opts.Authorize == nil {
		return nil
	}
	c, ok := callerOf(ctx)
	if !ok {
		return nil
	}
	return r.allow(ctx, capability, action, project, service, r.envOf(ctx, r.scope(c.owner, project), service))
}

// envOf is the environment scoped project's service container here was
// started with: "" for none, or no container.
func (r *Runtime) envOf(ctx context.Context, scoped, service string) string {
	name, _, _ := r.resolve(scoped, service)
	ci, err := r.Engine.Inspect(ctx, name)
	if err != nil {
		return ""
	}
	return ci.Labels[LabelEnv]
}

// rpcCapability is what each RPC needs of a person; "" for nothing
// (status, this machine's numbers). A method missing here is refused to
// people while Authorize is set: a new one must be added to be reached.
var rpcCapability = map[string]string{
	wire.MRunService:     policy.Run,
	wire.MRunProxy:       policy.Run,
	wire.MRemoveService:  policy.Run,
	wire.MWaitService:    policy.Run,
	wire.MRemoveProxy:    policy.Run,
	wire.MTeardown:       policy.Run,
	wire.MLogs:           policy.Logs,
	wire.MExec:           policy.Exec,
	wire.MWarmImage:      policy.Run,
	wire.MEnsureImage:    policy.Run,
	wire.MForgetBuilds:   policy.Run,
	wire.MVolumes:        policy.Run,
	wire.MVolumeExpect:   policy.Run,
	wire.MVolumeSend:     policy.Run,
	wire.MRemoveVolume:   policy.Run,
	wire.MRenameVolume:   policy.Run,
	wire.MUseShared:      policy.Run, // and deploy to start the team's server (UseShared)
	wire.MSharedDatabase: policy.Run,
	wire.MTeamBase:       policy.Run,
	wire.MStatus:         "",
	wire.MTraffic:        "",
	wire.MStats:          "",
	wire.MTeamInfo:       "",
	wire.MCaps:           "",
	wire.MHostPorts:      policy.Run,
	wire.MUpdate:         AdminOnly,
}

// onContainer lists the RPCs about a service's existing container: they
// are asked with the environment it was started with.
var onContainer = map[string]bool{wire.MLogs: true, wire.MExec: true, wire.MRemoveService: true, wire.MWaitService: true}

// authorizeRPC asks whether the person behind ctx may call method with
// params.
func (r *Runtime) authorizeRPC(ctx context.Context, method string, params json.RawMessage) error {
	if r.opts.Authorize == nil {
		return nil
	}
	if _, ok := callerOf(ctx); !ok {
		return nil
	}
	capability, ok := rpcCapability[method]
	if !ok {
		return fmt.Errorf("%s: not open to people here", method)
	}
	if capability == "" {
		return nil
	}
	if err := r.allowParams(ctx, capability, method, params, onContainer[method]); err != nil {
		return err
	}
	if method == wire.MRunService {
		return r.allowHostReaching(ctx, params)
	}
	return nil
}

// allowHostReaching lets only admins run a service whose compose settings
// reach past its container (wire.RunOptions.HostReaching): privileged, a
// host device or an added capability gives it the machine, and with it
// every other person's projects here.
func (r *Runtime) allowHostReaching(ctx context.Context, params json.RawMessage) error {
	var s wire.ServiceSpec
	if err := json.Unmarshal(params, &s); err != nil {
		return err
	}
	names := s.Run.HostReaching()
	if len(names) == 0 {
		return nil
	}
	if err := r.allow(ctx, AdminOnly, wire.MRunService, s.Project, s.Service, s.Environment); err != nil {
		return fmt.Errorf("%s sets %s, which only this machine's admins may run here: %w", s.Service, strings.Join(names, ", "), err)
	}
	return nil
}

// allowParams is allow for the project and service params name. Every
// op's params name them the same way (MUseShared's inside its spec), so
// one look serves them all. onContainer: the op is about a service's
// existing container (allowOn).
func (r *Runtime) allowParams(ctx context.Context, capability, action string, params json.RawMessage, onContainer bool) error {
	if r.opts.Authorize == nil {
		return nil
	}
	if _, ok := callerOf(ctx); !ok {
		return nil
	}
	var t struct {
		Project, Service, Environment string
		Spec                          *struct{ Project, Service string }
	}
	if len(params) > 0 {
		if err := json.Unmarshal(params, &t); err != nil {
			return err
		}
	}
	if t.Spec != nil {
		t.Project, t.Service = t.Spec.Project, t.Spec.Service
	}
	if onContainer {
		return r.allowOn(ctx, capability, action, t.Project, t.Service)
	}
	return r.allow(ctx, capability, action, t.Project, t.Service, t.Environment)
}
