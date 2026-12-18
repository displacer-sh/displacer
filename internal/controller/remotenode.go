package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// RemoteNode is an agent, reached through whichever session its link has.
type RemoteNode struct {
	name  string
	peers func(name string) (*tunnel.Peer, error)
	// dial, if set, opens a service's stream over a session in place of
	// the session's own Dial (WithDial).
	dial func(ctx context.Context, p *tunnel.Peer, project, service string, port int) (net.Conn, error)
}

// NewRemoteNode is the agent called name, reached through the session
// peers gives for it at each call.
func NewRemoteNode(name string, peers func(string) (*tunnel.Peer, error)) *RemoteNode {
	return &RemoteNode{name: name, peers: peers}
}

// WithDial makes Dial open streams with dial, given the session the node
// is reached over. The daemon passes its mesh's, which moves a dial off a
// hole-punched path that goes quiet. It returns r.
func (r *RemoteNode) WithDial(dial func(ctx context.Context, p *tunnel.Peer, project, service string, port int) (net.Conn, error)) *RemoteNode {
	r.dial = dial
	return r
}

// get is the agent's current session, or ErrNotConnected wrapping why.
func (r *RemoteNode) get() (*tunnel.Peer, error) {
	p, err := r.peers(r.name)
	if err != nil {
		return nil, fmt.Errorf("node %s: %w (%w)", r.name, ErrNotConnected, err)
	}
	return p, nil
}

// Name is the node's name.
func (r *RemoteNode) Name() string { return r.name }

// call calls method m on the agent.
func (r *RemoteNode) call(ctx context.Context, m string, params, result any) error {
	p, err := r.get()
	if err != nil {
		return err
	}
	return p.Call(ctx, m, params, result)
}

// RunService (re)creates a service's real container and waits until it's
// ready, or with NoWait until it has started.
func (r *RemoteNode) RunService(ctx context.Context, s wire.ServiceSpec) error {
	return r.call(ctx, wire.MRunService, s, nil)
}

// WaitService waits for a service started with NoWait.
func (r *RemoteNode) WaitService(ctx context.Context, ref wire.Ref) error {
	return r.callFor(ctx, wire.FeatWaitService, wire.MWaitService, ref, nil)
}

// RemoveService removes a service's real container.
func (r *RemoteNode) RemoveService(ctx context.Context, ref wire.Ref) error {
	return r.call(ctx, wire.MRemoveService, ref, nil)
}

// RunProxy creates or retargets a service's stand-in, which forwards its
// name and ports to where the service runs. A stand-in for another
// instance's service (an overlay's) would reach the wrong one on an agent
// that drops TargetProject, so such a proxy needs the overlays feature.
// Hold is only a hint and needs no check: without it an agent refuses
// connections while a service moves, as every build before it did.
func (r *RemoteNode) RunProxy(ctx context.Context, p wire.ProxySpec) error {
	if p.TargetProject != "" {
		v, err := r.Version(ctx)
		if err != nil {
			return err
		}
		if !v.Has(wire.FeatOverlays) {
			return featureErr{&wire.FeatureError{Node: r.name, Version: v.Version, Feature: wire.FeatOverlays}}
		}
	}
	return r.call(ctx, wire.MRunProxy, p, nil)
}

// RemoveProxy removes a service's stand-in.
func (r *RemoteNode) RemoveProxy(ctx context.Context, ref wire.Ref) error {
	return r.call(ctx, wire.MRemoveProxy, ref, nil)
}

// Status lists the state of a project's containers on the node.
func (r *RemoteNode) Status(ctx context.Context, project string) ([]wire.ContainerState, error) {
	var out []wire.ContainerState
	return out, r.call(ctx, wire.MStatus, wire.Ref{Project: project}, &out)
}

// Logs returns recent output of a service's real container.
func (r *RemoteNode) Logs(ctx context.Context, ref wire.Ref) (string, error) {
	var out string
	return out, r.call(ctx, wire.MLogs, ref, &out)
}

// Exec runs a command in a service's real container.
func (r *RemoteNode) Exec(ctx context.Context, p wire.ExecParams) (wire.ExecResult, error) {
	var out wire.ExecResult
	return out, r.call(ctx, wire.MExec, p, &out)
}

// Teardown removes everything a project has on the node.
func (r *RemoteNode) Teardown(ctx context.Context, project string) error {
	return r.call(ctx, wire.MTeardown, wire.Ref{Project: project}, nil)
}

// Stats samples the node's engine.
func (r *RemoteNode) Stats(ctx context.Context) (wire.MachineStats, error) {
	var out wire.MachineStats
	return out, unsupported(r.callFor(ctx, wire.FeatStats, wire.MStats, struct{}{}, &out))
}

// Caps is what the node's engine can do. An agent from before capabilities
// is a Docker one.
func (r *RemoteNode) Caps(ctx context.Context) (wire.Caps, error) {
	var out wire.Caps
	err := unsupported(r.callFor(ctx, wire.FeatCaps, wire.MCaps, struct{}{}, &out))
	if errors.Is(err, ErrUnsupported) {
		return wire.DockerCaps, nil
	}
	return out, err
}

// Traffic is what the node's proxies for project have carried.
func (r *RemoteNode) Traffic(ctx context.Context, project string) ([]wire.Traffic, error) {
	var out []wire.Traffic
	return out, unsupported(r.callFor(ctx, wire.FeatTraffic, wire.MTraffic, wire.Ref{Project: project}, &out))
}

// Volumes reports the node's engine and the state of a project's volumes.
func (r *RemoteNode) Volumes(ctx context.Context, p wire.VolumesParams) (wire.VolumesInfo, error) {
	var out wire.VolumesInfo
	return out, unsupported(r.callFor(ctx, wire.FeatVolumeMoves, wire.MVolumes, p, &out))
}

// ExpectVolume lets a peer send the node a volume once, with the transfer's
// ticket. Progress is heard only from this machine's node, so progress is
// ignored.
func (r *RemoteNode) ExpectVolume(ctx context.Context, t wire.VolumeTransfer, _ node.Progress) error {
	return unsupported(r.callFor(ctx, wire.FeatVolumeMoves, wire.MVolumeExpect, t, nil))
}

// SendVolume sends one of the node's volumes to the peer expecting it.
// Progress is heard only from this machine's node, so progress is ignored.
func (r *RemoteNode) SendVolume(ctx context.Context, t wire.VolumeTransfer, _ node.Progress) (wire.VolumeCopied, error) {
	var out wire.VolumeCopied
	return out, unsupported(r.callFor(ctx, wire.FeatVolumeMoves, wire.MVolumeSend, t, &out))
}

// RemoveVolume removes one of a project's volumes from the node.
func (r *RemoteNode) RemoveVolume(ctx context.Context, p wire.VolumeParams) error {
	return unsupported(r.callFor(ctx, wire.FeatVolumeMoves, wire.MRemoveVolume, p, nil))
}

// RenameVolume keeps one of a project's volumes under another name.
func (r *RemoteNode) RenameVolume(ctx context.Context, p wire.VolumeRename) error {
	return unsupported(r.callFor(ctx, wire.FeatRenameVolume, wire.MRenameVolume, p, nil))
}

// EnsureImage pulls an image if the node doesn't have it.
func (r *RemoteNode) EnsureImage(ctx context.Context, image string) error {
	return unsupported(r.callFor(ctx, wire.FeatVolumeMoves, wire.MEnsureImage, wire.ImageParams{Image: image}, nil))
}

// ForgetBuilds deletes the caller's builds of instances that are gone.
func (r *RemoteNode) ForgetBuilds(ctx context.Context, p wire.ForgetBuilds) (wire.ForgotBuilds, error) {
	var out wire.ForgotBuilds
	return out, forgetUnsupported(r.callFor(ctx, wire.FeatForgetBuilds, wire.MForgetBuilds, p, &out))
}

// forgetUnsupported is unsupported for forgetBuilds. An older agent also
// checks a team member's calls against a table that lacks the method,
// and refuses before it could say it doesn't know it.
func forgetUnsupported(err error) error {
	if err != nil && strings.Contains(err.Error(), "not open to people here") {
		return fmt.Errorf("%w (%w)", ErrUnsupported, err)
	}
	return unsupported(err)
}

// WarmImage pulls a registry image ahead of a move, if the node lacks it.
func (r *RemoteNode) WarmImage(ctx context.Context, image string) (wire.ImageWarmed, error) {
	var out wire.ImageWarmed
	return out, unsupported(r.callFor(ctx, wire.FeatWarmImage, wire.MWarmImage, wire.ImageParams{Image: image}, &out))
}

// UseShared uses the team's shared server for a service.
func (r *RemoteNode) UseShared(ctx context.Context, p wire.SharedParams) (wire.SharedServer, error) {
	var out wire.SharedServer
	return out, unsupported(r.callFor(ctx, wire.FeatTeams, wire.MUseShared, p, &out))
}

// DumpDB writes a database to w.
func (r *RemoteNode) DumpDB(ctx context.Context, p wire.DBStream, w io.Writer) error {
	pr, err := r.get()
	if err != nil {
		return err
	}
	if err := r.need(pr, wire.FeatDBStreams); err != nil {
		return err
	}
	return unsupportedOp(pr.Receive(ctx, wire.OpDBOut, p, w, nil))
}

// RestoreDB makes a database a fresh one holding the dump read from the
// stream, keeping what was there aside.
func (r *RemoteNode) RestoreDB(ctx context.Context, p wire.DBStream, rd io.Reader) (wire.DBRestored, error) {
	pr, err := r.get()
	if err != nil {
		return wire.DBRestored{}, err
	}
	if err := r.need(pr, wire.FeatDBStreams); err != nil {
		return wire.DBRestored{}, err
	}
	var out wire.DBRestored
	return out, unsupportedOp(pr.Send(ctx, wire.OpDBIn, p, wire.Frame(rd), &out))
}

// unsupportedOp is unsupported for a stream op an older agent doesn't know.
func unsupportedOp(err error) error {
	if err != nil && strings.Contains(err.Error(), "unknown op") {
		return fmt.Errorf("%w (%w)", ErrUnsupported, err)
	}
	return err
}

// Team is this owner's team on the node, "" for none.
func (r *RemoteNode) Team(ctx context.Context) (string, error) {
	var out wire.TeamInfo
	return out.Team, unsupported(r.callFor(ctx, wire.FeatTeams, wire.MTeamInfo, struct{}{}, &out))
}

// TeamBase joins or leaves the team's base of a project on the node.
func (r *RemoteNode) TeamBase(ctx context.Context, p wire.TeamBaseParams) (wire.TeamBase, error) {
	var out wire.TeamBase
	return out, unsupported(r.callFor(ctx, wire.FeatTeamBase, wire.MTeamBase, p, &out))
}

// SharedDatabase makes or drops a worktree's database on the team's shared
// server.
func (r *RemoteNode) SharedDatabase(ctx context.Context, p wire.SharedDatabaseParams) (wire.SharedDatabase, error) {
	var out wire.SharedDatabase
	return out, unsupported(r.callFor(ctx, wire.FeatTeams, wire.MSharedDatabase, p, &out))
}

// unsupported turns an older agent's answer to a method it doesn't know
// into ErrUnsupported.
func unsupported(err error) error {
	if err != nil && strings.Contains(err.Error(), "unknown method") {
		return fmt.Errorf("%w (%w)", ErrUnsupported, err)
	}
	return err
}

// Build builds an image on the node from a tar build context.
// A node that can't build with the args and target asked for is refused.
func (r *RemoteNode) Build(ctx context.Context, bp wire.BuildParams, t io.Reader) error {
	p, err := r.get()
	if err != nil {
		return err
	}
	v, err := r.Version(ctx)
	if err != nil {
		return err
	}
	var fe *wire.FeatureError
	if errors.As(wire.GateBuild(bp, bp.Tag, r.name, v.Version, v.Has), &fe) {
		return featureErr{fe}
	}
	return p.Build(ctx, bp, t)
}

// Dial opens a stream to a port of a project's service on the node. The
// agent knows this machine by its certificate, so the stream names no
// caller.
func (r *RemoteNode) Dial(ctx context.Context, project, service string, port int) (net.Conn, error) {
	p, err := r.get()
	if err != nil {
		return nil, err
	}
	if r.dial != nil {
		return r.dial(ctx, p, project, service, port)
	}
	return p.Dial(ctx, "", project, service, port)
}
