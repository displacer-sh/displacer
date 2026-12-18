package controller

import (
	"context"
	"errors"
	"io"
	"net"

	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/wire"
)

// LocalNode is this machine's runtime as a Node.
type LocalNode struct{ RT *node.Runtime }

// Name is the node's name.
func (l LocalNode) Name() string { return l.RT.Name }

// RunService (re)creates a service's real container and waits until it's
// ready, or with NoWait until it has started.
func (l LocalNode) RunService(ctx context.Context, s wire.ServiceSpec) error {
	return l.RT.RunService(ctx, s)
}

// WaitService waits for a service started with NoWait.
func (l LocalNode) WaitService(ctx context.Context, r wire.Ref) error {
	return l.RT.WaitService(ctx, r)
}

// RemoveService removes a service's real container.
func (l LocalNode) RemoveService(ctx context.Context, r wire.Ref) error {
	return l.RT.RemoveService(ctx, r)
}

// RunProxy creates or retargets a service's stand-in, which forwards its
// name and ports to where the service runs.
func (l LocalNode) RunProxy(ctx context.Context, p wire.ProxySpec) error {
	return l.RT.RunProxy(ctx, p)
}

// RemoveProxy removes a service's stand-in.
func (l LocalNode) RemoveProxy(ctx context.Context, r wire.Ref) error {
	return l.RT.RemoveProxy(ctx, r)
}

// Status lists the state of a project's containers on the node.
func (l LocalNode) Status(ctx context.Context, p string) ([]wire.ContainerState, error) {
	return l.RT.Status(ctx, p)
}

// Logs returns recent output of a service's real container.
func (l LocalNode) Logs(ctx context.Context, r wire.Ref) (string, error) { return l.RT.Logs(ctx, r) }

// Exec runs a command in a service's real container.
func (l LocalNode) Exec(ctx context.Context, p wire.ExecParams) (wire.ExecResult, error) {
	return l.RT.Exec(ctx, p)
}

// Teardown removes everything a project has on the node.
func (l LocalNode) Teardown(ctx context.Context, p string) error { return l.RT.Teardown(ctx, p) }

// Build builds an image on the node from a tar build context.
func (l LocalNode) Build(ctx context.Context, p wire.BuildParams, t io.Reader) error {
	return l.RT.Build(ctx, t, p)
}

// Dial opens a stream to a port of a project's service on the node.
func (l LocalNode) Dial(ctx context.Context, project, service string, port int) (net.Conn, error) {
	return l.RT.DialService(ctx, project, service, port)
}

// Stats samples the node's engine.
func (l LocalNode) Stats(ctx context.Context) (wire.MachineStats, error) { return l.RT.Stats(ctx) }

// Caps is what the node's engine can do.
func (l LocalNode) Caps(context.Context) (wire.Caps, error) { return l.RT.Caps(), nil }

// Traffic is what the node's proxies for project have carried.
func (l LocalNode) Traffic(_ context.Context, project string) ([]wire.Traffic, error) {
	return l.RT.Traffic(project), nil
}

// Volumes reports the node's engine and the state of a project's volumes.
func (l LocalNode) Volumes(ctx context.Context, p wire.VolumesParams) (wire.VolumesInfo, error) {
	return l.RT.Volumes(ctx, p)
}

// ExpectVolume lets a peer send the node a volume once, with the transfer's
// ticket. progress, if set, hears how much has arrived.
func (l LocalNode) ExpectVolume(_ context.Context, t wire.VolumeTransfer, progress node.Progress) error {
	return l.RT.ExpectVolume(t, progress)
}

// SendVolume sends one of the node's volumes to the peer expecting it.
// progress, if set, hears how much has gone.
func (l LocalNode) SendVolume(ctx context.Context, t wire.VolumeTransfer, progress node.Progress) (wire.VolumeCopied, error) {
	return l.RT.SendVolume(ctx, t, progress)
}

// RemoveVolume removes one of a project's volumes from the node.
func (l LocalNode) RemoveVolume(ctx context.Context, p wire.VolumeParams) error {
	return l.RT.RemoveVolume(ctx, p)
}

// RenameVolume keeps one of a project's volumes under another name.
func (l LocalNode) RenameVolume(ctx context.Context, p wire.VolumeRename) error {
	return l.RT.RenameVolume(ctx, p)
}

// EnsureImage pulls an image if the node doesn't have it.
func (l LocalNode) EnsureImage(ctx context.Context, image string) error {
	return l.RT.EnsureImage(ctx, image)
}

// ForgetBuilds deletes the caller's builds of instances that are gone.
func (l LocalNode) ForgetBuilds(ctx context.Context, p wire.ForgetBuilds) (wire.ForgotBuilds, error) {
	return l.RT.ForgetBuilds(ctx, "", p)
}

// WarmImage pulls a registry image ahead of a move, if the node lacks it.
func (l LocalNode) WarmImage(ctx context.Context, image string) (wire.ImageWarmed, error) {
	return l.RT.WarmImage(ctx, image)
}

// UseShared uses the team's shared server for a service. This machine
// shares nothing, so the answer is always empty.
func (l LocalNode) UseShared(context.Context, wire.SharedParams) (wire.SharedServer, error) {
	return wire.SharedServer{}, nil
}

// Team is this owner's team on the node, "" for none. This machine is on no
// team.
func (l LocalNode) Team(context.Context) (string, error) { return "", nil }

// TeamBase joins or leaves the team's base of a project on the node. This
// machine runs no team bases, so the answer is always empty.
func (l LocalNode) TeamBase(context.Context, wire.TeamBaseParams) (wire.TeamBase, error) {
	return wire.TeamBase{}, nil
}

// DumpDB writes a database to w.
func (l LocalNode) DumpDB(ctx context.Context, p wire.DBStream, w io.Writer) error {
	return l.RT.DumpDB(ctx, "", p, w)
}

// RestoreDB makes a database a fresh one holding the dump read from the
// stream, keeping what was there aside.
func (l LocalNode) RestoreDB(ctx context.Context, p wire.DBStream, r io.Reader) (wire.DBRestored, error) {
	return l.RT.RestoreDB(ctx, "", p, r)
}

// SharedDatabase makes or drops a worktree's database on the team's shared
// server. This machine runs no shared servers, so it always fails.
func (l LocalNode) SharedDatabase(context.Context, wire.SharedDatabaseParams) (wire.SharedDatabase, error) {
	return wire.SharedDatabase{}, errors.New("this machine runs no shared servers")
}

// HasImage reports whether this machine has an image (warm.go).
func (l LocalNode) HasImage(ctx context.Context, image string) (bool, error) {
	return l.RT.HasImage(ctx, image)
}
