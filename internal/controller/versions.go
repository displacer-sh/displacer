package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// A node's build says what it has (wire.Version, from the handshake).
// Before an action that needs a feature the controller checks the node
// has it, and refuses that action for that node with a reason naming the
// node, its build and the release that adds the feature. A node from
// before versions (legacy) lists nothing: it's probed once per session
// (its caps answer shows the features every node that answers it has),
// and an action it can't be shown to have is tried, its "unknown method"
// answer read as ErrUnsupported as before.

// NodeVersion is a node's build and the features it has.
type NodeVersion struct {
	wire.Version
	// Shown is, for a legacy node, what probing showed it has.
	Shown []string `json:"shown,omitempty"`
}

// Has reports whether the node has feature f.
func (v NodeVersion) Has(f string) bool {
	return v.Version.Has(f) || slices.Contains(v.Shown, f)
}

// versioned is a Node that can say what its build has. Others (this
// machine's node, and test nodes) run this build.
type versioned interface {
	Version(ctx context.Context) (NodeVersion, error)
}

// nodeVersion is node n's build.
func (c *Controller) nodeVersion(ctx context.Context, n string) (NodeVersion, error) {
	if vn, ok := c.nodeFor(n).(versioned); ok {
		return vn.Version(ctx)
	}
	return NodeVersion{Version: wire.This()}, nil
}

// Version is the agent's build, probing a legacy agent once per session.
func (r *RemoteNode) Version(ctx context.Context) (NodeVersion, error) {
	p, err := r.get()
	if err != nil {
		return NodeVersion{}, err
	}
	if err := ProbeLegacy(ctx, p); err != nil {
		return NodeVersion{}, err
	}
	shown, _ := p.Shown()
	return NodeVersion{Version: p.Version, Shown: shown}, nil
}

// ProbeLegacy asks a legacy node for its caps, once per session, and
// records what that shows it has (tunnel.Peer.SetShown). A node that
// sends a version isn't probed.
// A failure that isn't an answer is returned, and the node is probed again
// next time.
func ProbeLegacy(ctx context.Context, p *tunnel.Peer) error {
	if !p.Version.Legacy() {
		return nil
	}
	if _, probed := p.Shown(); probed {
		return nil
	}
	var caps wire.Caps
	err := unsupported(p.Call(ctx, wire.MCaps, struct{}{}, &caps))
	if err != nil && !errors.Is(err, ErrUnsupported) {
		return err
	}
	p.SetShown(wire.LegacyShown(caps, err == nil))
	return nil
}

// featureErr is an action refused because a node's build lacks a
// feature. It is ErrUnsupported too, so callers that cope with an older
// node's "unknown method" cope with it the same way.
type featureErr struct{ *wire.FeatureError }

func (e featureErr) Unwrap() []error { return []error{ErrUnsupported, e.FeatureError} }

// need refuses an action whose feature a node's build lacks. A legacy
// node isn't refused here: the call is tried, as before versions.
func (r *RemoteNode) need(p *tunnel.Peer, f string) error {
	var fe *wire.FeatureError
	if errors.As(wire.Need(r.name, p.Version, f), &fe) {
		return featureErr{fe}
	}
	return nil
}

// callFor runs an RPC that needs feature f.
func (r *RemoteNode) callFor(ctx context.Context, f, m string, params, result any) error {
	p, err := r.get()
	if err != nil {
		return err
	}
	if err := r.need(p, f); err != nil {
		return err
	}
	return p.Call(ctx, m, params, result)
}

// gateSpec is spec as node n can run it (wire.GateSpec): settings it
// can't honor are dropped with a warning in the instance's events, and
// one it must honor refuses the placement.
func (c *Controller) gateSpec(ctx context.Context, n string, spec wire.ServiceSpec) (wire.ServiceSpec, error) {
	v, err := c.nodeVersion(ctx, n)
	if err != nil {
		return spec, err
	}
	out, dropped, err := wire.GateSpec(spec, n, v.Version, v.Has)
	if err != nil {
		return spec, err
	}
	for _, d := range dropped {
		c.event("warning: %s", wire.DroppedNote(spec.Service, n, v.Version, d))
	}
	if note := c.imagePortsNote(spec.Service, n, v); note != "" {
		c.event("warning: %s", note)
	}
	out, note := c.engineReplicas(ctx, n, out)
	if note != "" {
		c.event("warning: %s", note)
	}
	out, note = c.engineRestart(ctx, n, out)
	if note != "" {
		c.event("warning: %s", note)
	}
	return out, nil
}

// engineRestart is spec as node n's engine runs it: restarted unless
// stopped, and a note saying so, where the engine can't leave a service
// exited (Caps.Unsupported lists "restart", as Kubernetes's does: a
// Deployment's pods always restart).
func (c *Controller) engineRestart(ctx context.Context, n string, spec wire.ServiceSpec) (wire.ServiceSpec, string) {
	if !wire.RunsOnce(spec.Restart) {
		return spec, ""
	}
	caps, err := c.nodeFor(n).Caps(ctx)
	if err != nil || !slices.Contains(caps.Unsupported, "restart") {
		return spec, ""
	}
	note := fmt.Sprintf("%s restarts on %s whenever it exits, not as its restart: %s says: %s runs a service that way", spec.Service, n, spec.Restart, caps.Engine)
	spec.Restart = ""
	return spec, note
}

// engineReplicas is spec as node n's engine runs it: with one container,
// and a note saying so, where the engine can't run more (Caps.Unsupported
// lists "replicas", as Kubernetes's does).
func (c *Controller) engineReplicas(ctx context.Context, n string, spec wire.ServiceSpec) (wire.ServiceSpec, string) {
	if spec.Replicas <= 1 {
		return spec, ""
	}
	caps, err := c.nodeFor(n).Caps(ctx)
	if err != nil || !slices.Contains(caps.Unsupported, "replicas") {
		return spec, ""
	}
	note := fmt.Sprintf("%s runs one container on %s, not its deploy.replicas: %d: %s runs one per service", spec.Service, n, spec.Replicas, caps.Engine)
	spec.Replicas, spec.ReplicaAliases = 0, nil
	return spec, note
}

// checkSpec refuses, before anything stops, a placement of svc on n that
// needs a feature n's build lacks.
func (c *Controller) checkSpec(ctx context.Context, svc, n string) error {
	v, err := c.nodeVersion(ctx, n)
	if err != nil {
		return err
	}
	if _, _, err = wire.GateSpec(c.runSpec(svc, n), n, v.Version, v.Has); err != nil {
		return err
	}
	if s := c.proj.Services[svc]; s.Build != nil {
		return wire.GateBuild(BuildParamsFor(s, ""), svc, n, v.Version, v.Has)
	}
	return nil
}

// specWarnings says which of svc's settings node n's build doesn't honor,
// for a placement's notes (the events say it too, from gateSpec).
func (c *Controller) specWarnings(ctx context.Context, svc, n string) []string {
	v, err := c.nodeVersion(ctx, n)
	if err != nil {
		return nil
	}
	_, dropped, _ := wire.GateSpec(c.runSpec(svc, n), n, v.Version, v.Has)
	out := make([]string, 0, len(dropped))
	for _, d := range dropped {
		out = append(out, wire.DroppedNote(svc, n, v.Version, d))
	}
	if note := c.imagePortsNote(svc, n, v); note != "" {
		out = append(out, note)
	}
	if _, note := c.engineReplicas(ctx, n, c.runSpec(svc, n)); note != "" {
		out = append(out, note)
	}
	return out
}
