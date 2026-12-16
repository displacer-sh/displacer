package control

import (
	"context"
	"strings"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// Caller runs one RPC: a *tunnel.Peer to a control node, or
// [Server.Local] in the same process.
type Caller interface {
	// Call calls method with params, decoding the answer into result
	// unless result is nil.
	Call(ctx context.Context, method string, params, result any) error
}

// Client is the control plane's methods, typed, for devices and machines.
// It covers extensions' methods too, which a control plane without them
// answers as unknown methods. Methods marked (admins) are refused unless
// the caller is a device of a team owner or admin.
type Client struct {
	// C carries the calls.
	C Caller
}

// Info returns the control plane's key and name, and whether it serves
// team. Anyone may ask.
func (c Client) Info(ctx context.Context, team string) (wire.CtlInfo, error) {
	var out wire.CtlInfo
	return out, c.C.Call(ctx, wire.MCtlInfo, wire.CtlInfoParams{Team: team}, &out)
}

// Sync returns up to 1000 of team's records with seq greater than after.
// Ask again from the last one's seq for more.
func (c Client) Sync(ctx context.Context, team string, after uint64) ([]trust.Record, error) {
	var out wire.CtlRecords
	return out.Records, c.C.Call(ctx, wire.MCtlSync, wire.CtlSyncParams{Team: team, After: after}, &out)
}

// Append appends a signed record and returns the new head. A team record
// at seq 1 under a new ID creates that team.
func (c Client) Append(ctx context.Context, r trust.Record) (wire.CtlAppendResult, error) {
	var out wire.CtlAppendResult
	return out, c.C.Call(ctx, wire.MCtlAppend, wire.CtlAppendParams{Record: r}, &out)
}

// Cert asks for a certificate for this node in team, saying it runs
// build. A control plane from before builds were sent refuses the field,
// and Cert then asks again without it. That's safe: such a control plane
// can't enforce a minimum build, since it can't read the record that sets
// one.
func (c Client) Cert(ctx context.Context, team, build string) (trust.Cert, error) {
	var out trust.Cert
	err := c.C.Call(ctx, wire.MCtlCert, wire.CtlCertParams{Team: team, Build: build}, &out)
	if err != nil && build != "" && strings.Contains(err.Error(), `unknown field "build"`) {
		out = trust.Cert{}
		err = c.C.Call(ctx, wire.MCtlCert, wire.CtlCertParams{Team: team}, &out)
	}
	return out, err
}

// Enroll asks to join a team with a one-time code, from a node the team
// doesn't know yet. An admin then approves or refuses the request.
func (c Client) Enroll(ctx context.Context, p wire.CtlEnrollParams) (wire.CtlEnrollResult, error) {
	var out wire.CtlEnrollResult
	return out, c.C.Call(ctx, wire.MCtlEnroll, p, &out)
}

// EnrollStatus returns where this node's request id stands. Only the
// certificate that made the request may ask.
func (c Client) EnrollStatus(ctx context.Context, id int64) (string, error) {
	var out wire.CtlEnrollStatus
	return out.Status, c.C.Call(ctx, wire.MCtlEnrollStatus, wire.CtlEnrollStatusParams{ID: id}, &out)
}

// Pending returns team's pending enrollment requests (admins).
func (c Client) Pending(ctx context.Context, team string) ([]wire.CtlEnrollment, error) {
	var out []wire.CtlEnrollment
	return out, c.C.Call(ctx, wire.MCtlPending, wire.CtlTeamParams{Team: team}, &out)
}

// Approve approves enrollment request id with the signed device.add or
// machine.add record for it, which the control plane appends (admins).
func (c Client) Approve(ctx context.Context, id int64, r trust.Record) error {
	return c.C.Call(ctx, wire.MCtlResolve, wire.CtlResolveParams{ID: id, Status: wire.CtlApproved, Record: &r}, nil)
}

// Refuse refuses enrollment request id (admins).
func (c Client) Refuse(ctx context.Context, id int64) error {
	return c.C.Call(ctx, wire.MCtlResolve, wire.CtlResolveParams{ID: id, Status: wire.CtlRefused}, nil)
}

// Invite makes a one-time enrollment code (admins). The code is returned
// only this once.
func (c Client) Invite(ctx context.Context, p wire.CtlInviteParams) (wire.CtlInvite, error) {
	var out wire.CtlInvite
	return out, c.C.Call(ctx, wire.MCtlInvite, p, &out)
}

// EnvGet returns an environment's latest envelope. The caller checks it
// against the team's env.set record before trusting it.
func (c Client) EnvGet(ctx context.Context, team, env string) (wire.CtlEnvelope, error) {
	var out wire.CtlEnvelope
	return out, c.C.Call(ctx, wire.MCtlEnvGet, wire.CtlEnvGetParams{Team: team, Env: env}, &out)
}

// EnvPut stores an envelope its env.set record already names (admins).
func (c Client) EnvPut(ctx context.Context, p wire.CtlEnvPutParams) error {
	return c.C.Call(ctx, wire.MCtlEnvPut, p, nil)
}

// AuditAdd adds an entry to the team's audit log, as the calling node.
func (c Client) AuditAdd(ctx context.Context, p wire.CtlAuditAddParams) error {
	return c.C.Call(ctx, wire.MCtlAuditAdd, p, nil)
}

// AuditList returns team's audit entries (admins).
func (c Client) AuditList(ctx context.Context, p wire.CtlAuditListParams) ([]wire.CtlAuditEntry, error) {
	var out []wire.CtlAuditEntry
	return out, c.C.Call(ctx, wire.MCtlAuditList, p, &out)
}

// BrowserKeys returns team's browser keys waiting for admin.add (admins).
// A control plane without a web app answers it as an unknown method.
func (c Client) BrowserKeys(ctx context.Context, team string) ([]wire.CtlBrowserKey, error) {
	var out []wire.CtlBrowserKey
	return out, c.C.Call(ctx, wire.MCtlBrowserKeys, wire.CtlTeamParams{Team: team}, &out)
}
