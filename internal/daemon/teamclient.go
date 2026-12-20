package daemon

import (
	"context"
	"net/url"

	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// The CLI's side of the team API. Some of these routes are served only by
// a build whose Extension adds them; an open build answers them with an
// error.

// Team is the team this laptop is in.
func (cl *Client) Team(ctx context.Context) (device.Summary, error) {
	var out device.Summary
	return out, cl.do(ctx, "GET", "/v1/team", nil, &out)
}

// TeamCreate makes a team.
func (cl *Client) TeamCreate(ctx context.Context, in TeamCreateRequest) (device.Summary, error) {
	var out device.Summary
	return out, cl.do(ctx, "POST", "/v1/team/create", in, &out)
}

// TeamLeave leaves the team; newCert also replaces this daemon's
// certificate.
func (cl *Client) TeamLeave(ctx context.Context, newCert bool) error {
	return cl.do(ctx, "POST", "/v1/team/leave", LeaveRequest{NewCert: newCert}, nil)
}

// TeamMove moves a team of one's control plane to a `displacer control`.
func (cl *Client) TeamMove(ctx context.Context, in MoveRequest) (device.Summary, error) {
	var out device.Summary
	return out, cl.do(ctx, "POST", "/v1/team/move", in, &out)
}

// SetMinBuild sets the oldest displacer release the team accepts; ""
// clears it.
func (cl *Client) SetMinBuild(ctx context.Context, build string) (device.Summary, error) {
	var out device.Summary
	return out, cl.do(ctx, "POST", "/v1/team/minbuild", MinBuildRequest{Build: build}, &out)
}

// RenameTeam signs a new name for the team.
func (cl *Client) RenameTeam(ctx context.Context, name string) (device.Summary, error) {
	var out device.Summary
	return out, cl.do(ctx, "POST", "/v1/team/rename", RenameRequest{Name: name}, &out)
}

// Join asks to join a team with an invitation.
func (cl *Client) Join(ctx context.Context, in JoinRequest) (device.JoinRequest, error) {
	var out device.JoinRequest
	return out, cl.do(ctx, "POST", "/v1/team/join", in, &out)
}

// PendingJoin is the join waiting for approval, or an error if none is.
func (cl *Client) PendingJoin(ctx context.Context) (device.JoinRequest, error) {
	var out device.JoinRequest
	return out, cl.do(ctx, "GET", "/v1/team/join", nil, &out)
}

// JoinWait blocks until the join is approved or refused.
func (cl *Client) JoinWait(ctx context.Context) (device.TeamFile, error) {
	var out device.TeamFile
	return out, cl.do(ctx, "POST", "/v1/team/join/wait", struct{}{}, &out)
}

// Machines is the team's machines and their links.
func (cl *Client) Machines(ctx context.Context) ([]MachineView, error) {
	var out []MachineView
	return out, cl.do(ctx, "GET", "/v1/machines", nil, &out)
}

// MachineOffer starts adding a machine and returns the words it offers.
func (cl *Client) MachineOffer(ctx context.Context, in MachineOffer) (wire.EnrollOffer, error) {
	var out wire.EnrollOffer
	return out, cl.do(ctx, "POST", "/v1/machines/offer", in, &out)
}

// MachineConfirm adds a machine that offered itself, with tags.
func (cl *Client) MachineConfirm(ctx context.Context, name string, tags []string) (device.MachineInfo, error) {
	var out device.MachineInfo
	return out, cl.do(ctx, "POST", "/v1/machines/confirm", MachineTagRequest{Name: name, Tags: tags}, &out)
}

// MachineAddr sets where a team machine listens.
func (cl *Client) MachineAddr(ctx context.Context, name, addr string) error {
	return cl.do(ctx, "POST", "/v1/machines/addr", MachineAddr{Name: name, Addr: addr}, nil)
}

// MachineCancel drops a machine's offer.
func (cl *Client) MachineCancel(ctx context.Context, name string) error {
	return cl.do(ctx, "POST", "/v1/machines/cancel", nameRequest{Name: name}, nil)
}

// MachineTag sets a team machine's tags.
func (cl *Client) MachineTag(ctx context.Context, name string, tags []string) error {
	return cl.do(ctx, "POST", "/v1/machines/tag", MachineTagRequest{Name: name, Tags: tags}, nil)
}

// MachineRemove takes a machine out of the team.
func (cl *Client) MachineRemove(ctx context.Context, name string) error {
	return cl.do(ctx, "POST", "/v1/machines/rm", nameRequest{Name: name}, nil)
}

// Invite invites a person or a machine to the team.
func (cl *Client) Invite(ctx context.Context, in InviteRequest) (device.Invitation, error) {
	var out device.Invitation
	return out, cl.do(ctx, "POST", "/v1/invite", in, &out)
}

// Enrollments is the devices and machines waiting for approval.
func (cl *Client) Enrollments(ctx context.Context) ([]wire.CtlEnrollment, error) {
	var out []wire.CtlEnrollment
	return out, cl.do(ctx, "GET", "/v1/enrollments", nil, &out)
}

// Resolve approves or refuses an enrollment.
func (cl *Client) Resolve(ctx context.Context, in ApproveRequest) error {
	return cl.do(ctx, "POST", "/v1/enrollments/resolve", in, nil)
}

// People is the team's people.
func (cl *Client) People(ctx context.Context) ([]PersonView, error) {
	var out []PersonView
	return out, cl.do(ctx, "GET", "/v1/people", nil, &out)
}

// SetRole gives a person a role.
func (cl *Client) SetRole(ctx context.Context, person, role string) error {
	return cl.do(ctx, "POST", "/v1/people/role", RoleRequest{Person: person, Role: role}, nil)
}

// RemovePerson takes a person out of the team.
func (cl *Client) RemovePerson(ctx context.Context, ref string) (trust.Person, error) {
	var out trust.Person
	return out, cl.do(ctx, "POST", "/v1/people/rm", idRequest{ID: ref}, &out)
}

// Devices is the team's devices.
func (cl *Client) Devices(ctx context.Context) ([]DeviceView, error) {
	var out []DeviceView
	return out, cl.do(ctx, "GET", "/v1/devices", nil, &out)
}

// RevokeDevice revokes a device.
func (cl *Client) RevokeDevice(ctx context.Context, ref string) (trust.Device, error) {
	var out trust.Device
	return out, cl.do(ctx, "POST", "/v1/devices/revoke", idRequest{ID: ref}, &out)
}

// Policy is the team's access policy document.
func (cl *Client) Policy(ctx context.Context) (string, error) {
	var out struct{ Document string }
	return out.Document, cl.do(ctx, "GET", "/v1/policy", nil, &out)
}

// SetPolicy replaces the team's access policy document.
func (cl *Client) SetPolicy(ctx context.Context, doc string) error {
	return cl.do(ctx, "POST", "/v1/policy", struct{ Document string }{doc}, nil)
}

// Envs is the team's sealed environments, without their values.
func (cl *Client) Envs(ctx context.Context) ([]trust.Env, error) {
	var out []trust.Env
	return out, cl.do(ctx, "GET", "/v1/envs", nil, &out)
}

// SetEnv changes a sealed environment.
func (cl *Client) SetEnv(ctx context.Context, in EnvRequest) (trust.Env, error) {
	var out trust.Env
	return out, cl.do(ctx, "POST", "/v1/envs/set", in, &out)
}

// Env is a sealed environment's names, and with reveal its values.
func (cl *Client) Env(ctx context.Context, name string, reveal bool) (EnvView, error) {
	var out EnvView
	q := ""
	if reveal {
		q = "?reveal=1"
	}
	return out, cl.do(ctx, "GET", "/v1/envs/"+url.PathEscape(name)+q, nil, &out)
}
