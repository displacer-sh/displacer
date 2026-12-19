package device

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// Invitation is a one-time code for a person's device or a machine, and
// how to use it.
type Invitation struct {
	// Person is who the code is for. It's empty for a machine.
	Person trust.Person `json:"person"`
	// Code is TEAM:CODE, which the joining side takes whole.
	Code string `json:"code"`
	// Expires is when the code stops working.
	Expires time.Time `json:"expires"`
	// Control is the control plane the code is good with.
	Control ControlRef `json:"control"`
	// Token is the whole invite as one string (InviteToken), for a
	// person's device; "" for a machine.
	Token string `json:"token,omitempty"`
	// NoHub says why Token carries no pass onto the team's hub, when the
	// inviter is on one and couldn't get a pass.
	NoHub string `json:"noHub,omitempty"`
}

// Invite adds a person if the team doesn't have them yet, and makes a
// one-time code their device joins with. Adding a person takes an admin
// key, or the root key for an owner. A team whose control plane runs
// inside this daemon can't take others, since nobody else can reach it.
func (d *Device) Invite(ctx context.Context, identity, name, role string) (Invitation, error) {
	t, ok := d.Team()
	if !ok {
		return Invitation{}, ErrNoTeam
	}
	if t.Control.Embedded {
		return Invitation{}, errors.New("this team's control plane runs inside your daemon, which nobody else can reach; " +
			"run `displacer control` on a server and move it there: `displacer team move --control ADDR --control-fp FP`")
	}
	identity = strings.ToLower(strings.TrimSpace(identity))
	if !trust.ValidIdentity(identity) {
		return Invitation{}, fmt.Errorf("identity %q is not an email or github:login", identity)
	}
	p, err := d.ensurePerson(ctx, identity, name, role)
	if err != nil {
		return Invitation{}, err
	}
	c, err := d.caller(ctx)
	if err != nil {
		return Invitation{}, err
	}
	inv, err := c.Invite(ctx, wire.CtlInviteParams{Team: t.Team, Kind: wire.CtlKindDevice, PersonID: p.ID, Identity: identity})
	if err != nil {
		return Invitation{}, err
	}
	return Invitation{Person: p, Code: t.Team + ":" + inv.Code, Expires: inv.Expires, Control: t.Control}, nil
}

// InviteMachine makes a one-time code a machine named name joins with
// through the control plane (`displacer agent --join TEAM:CODE`). Admins
// only. A team of one adds machines with [Device.OfferMachine] instead,
// since machines can't reach a control plane inside the daemon.
func (d *Device) InviteMachine(ctx context.Context, name string) (Invitation, error) {
	t, ok := d.Team()
	if !ok {
		return Invitation{}, ErrNoTeam
	}
	if t.Control.Embedded {
		return Invitation{}, errors.New("this team's control plane runs inside your daemon, which machines can't reach; " +
			"use `displacer machine add NAME HOST:PORT CODE` with the code the machine's agent prints")
	}
	if _, err := d.adminKey(); err != nil {
		return Invitation{}, err
	}
	if !trust.ValidMachineName(name) {
		return Invitation{}, fmt.Errorf("machine name %q is not valid", name)
	}
	c, err := d.caller(ctx)
	if err != nil {
		return Invitation{}, err
	}
	inv, err := c.Invite(ctx, wire.CtlInviteParams{Team: t.Team, Kind: wire.CtlKindMachine, Name: name})
	if err != nil {
		return Invitation{}, err
	}
	return Invitation{Code: t.Team + ":" + inv.Code, Expires: inv.Expires, Control: t.Control}, nil
}

// ensurePerson finds the person with identity, or adds them with role
// (member when empty) and name (the identity when empty).
func (d *Device) ensurePerson(ctx context.Context, identity, name, role string) (trust.Person, error) {
	st, err := d.State()
	if err != nil {
		return trust.Person{}, err
	}
	if p, ok := st.PersonByIdentity(identity); ok {
		return p, nil
	}
	if role == "" {
		role = trust.RoleMember
	}
	if name == "" {
		name = identity
	}
	id, err := trust.NewID()
	if err != nil {
		return trust.Person{}, err
	}
	body := trust.PersonAddBody{ID: id, Name: name, Identity: identity, Role: role}
	if _, err := d.signedByRole(ctx, role == trust.RoleOwner, trust.KindPersonAdd, body); err != nil {
		return trust.Person{}, err
	}
	return trust.Person{ID: id, Name: name, Identity: identity, Role: role}, nil
}

// signedByRole appends a record signed by the root key when root is
// needed (owners), else by the admin key.
func (d *Device) signedByRole(ctx context.Context, root bool, kind string, body any) (trust.Record, error) {
	if !root {
		return d.adminRecord(ctx, kind, body)
	}
	k, ok := d.rootKey()
	if !ok {
		return trust.Record{}, errors.New("only the owner's device, which holds the team's root key, may do that")
	}
	return d.record(ctx, k, kind, body, appendSend)
}

// Pending lists the enrollment requests, of devices and machines, waiting
// for an admin.
func (d *Device) Pending(ctx context.Context) ([]wire.CtlEnrollment, error) {
	t, ok := d.Team()
	if !ok {
		return nil, ErrNoTeam
	}
	c, err := d.caller(ctx)
	if err != nil {
		return nil, err
	}
	return c.Pending(ctx, t.Team)
}

// Approve signs the device.add or machine.add for a pending request
// exactly as it asked (key, TLS certificate, the invited person or the
// machine's name), and approves it with the control plane, which appends
// the record as it approves. Tags apply to a machine. Admins only. It
// returns the request it approved.
func (d *Device) Approve(ctx context.Context, id int64, tags []string) (wire.CtlEnrollment, error) {
	e, err := d.pendingByID(ctx, id)
	if err != nil {
		return e, err
	}
	k, err := d.adminKey()
	if err != nil {
		return e, err
	}
	var kind string
	var body any
	switch e.Kind {
	case wire.CtlKindDevice:
		devID, err := trust.NewID()
		if err != nil {
			return e, err
		}
		kind, body = trust.KindDeviceAdd, trust.DeviceAddBody{ID: devID, Person: e.Person, Key: e.Key, TLS: e.TLS, Name: e.Name}
	case wire.CtlKindMachine:
		if tags == nil {
			tags = []string{}
		}
		kind, body = trust.KindMachineAdd, trust.MachineAddBody{Name: e.Name, Key: e.Key, TLS: e.TLS, Tags: tags}
	default:
		return e, fmt.Errorf("request %d is for a %s", id, e.Kind)
	}
	send := func(ctx context.Context, c control.Client, r trust.Record) error { return c.Approve(ctx, id, r) }
	if _, err = d.record(ctx, k, kind, body, send); err != nil {
		return e, err
	}
	return e, d.afterAdding(ctx, e.Name+" is approved")
}

// Refuse refuses a pending request. The control plane decides who may.
func (d *Device) Refuse(ctx context.Context, id int64) error {
	if _, err := d.pendingByID(ctx, id); err != nil {
		return err
	}
	c, err := d.caller(ctx)
	if err != nil {
		return err
	}
	return c.Refuse(ctx, id)
}

// pendingByID finds the pending request with id.
func (d *Device) pendingByID(ctx context.Context, id int64) (wire.CtlEnrollment, error) {
	ps, err := d.Pending(ctx)
	if err != nil {
		return wire.CtlEnrollment{}, err
	}
	for _, e := range ps {
		if e.ID == id {
			return e, nil
		}
	}
	return wire.CtlEnrollment{}, fmt.Errorf("no pending request %d", id)
}

// SetRole changes a person's role. Making or unmaking an owner takes the
// root key, and any other change an admin key. On the owner's device it
// also gives a new admin's devices admin keys, and takes them from
// someone who stops being one. Elsewhere, demoting someone who holds admin
// keys is refused, since only the root key can take those away.
func (d *Device) SetRole(ctx context.Context, personID, role string) error {
	st, err := d.State()
	if err != nil {
		return err
	}
	p, ok := st.Person(personID)
	if !ok {
		return fmt.Errorf("no person %s", personID)
	}
	var held []trust.Admin
	for _, a := range st.Admins() {
		if a.Person == p.ID {
			held = append(held, a)
		}
	}
	admin := role == trust.RoleAdmin || role == trust.RoleOwner
	root, haveRoot := d.rootKey()
	if !admin && len(held) > 0 && !haveRoot {
		return errors.New("they hold admin keys, which only the owner's device can take away")
	}
	owner := p.Role == trust.RoleOwner || role == trust.RoleOwner
	if _, err := d.signedByRole(ctx, owner, trust.KindPersonRole, trust.PersonRoleBody{ID: p.ID, Role: role}); err != nil {
		return err
	}
	if !haveRoot {
		return nil
	}
	return d.syncAdminKeys(ctx, root, st, p.ID, admin, held)
}

// syncAdminKeys makes a person's current devices their admin keys if
// admin, and removes the keys they hold if not.
func (d *Device) syncAdminKeys(ctx context.Context, root trust.Key, st *trust.State, person string, admin bool, held []trust.Admin) error {
	if !admin {
		for _, a := range held {
			if _, err := d.record(ctx, root, trust.KindAdminRemove, trust.AdminBody{Person: person, Key: a.Key}, appendSend); err != nil {
				return err
			}
		}
		return nil
	}
	for _, dv := range st.Devices() {
		if dv.Person != person || dv.Revoked || st.IsAdminKey(dv.Key.ID()) {
			continue
		}
		if _, err := d.record(ctx, root, trust.KindAdminAdd, trust.AdminBody{Person: person, Key: dv.Key}, appendSend); err != nil {
			return err
		}
	}
	return nil
}

// RemovePerson removes a person: their devices and admin keys go with
// them, and machines delete their containers, volumes and databases. It
// then re-seals the environments that were sealed to their devices. A
// device can't remove its own person.
func (d *Device) RemovePerson(ctx context.Context, personID string) error {
	st, err := d.State()
	if err != nil {
		return err
	}
	p, ok := st.Person(personID)
	if !ok {
		return fmt.Errorf("no person %s", personID)
	}
	t, _ := d.Team()
	if p.ID == t.Person {
		return errors.New("you can't remove yourself")
	}
	if _, err := d.signedByRole(ctx, p.Role == trust.RoleOwner, trust.KindPersonRemove, trust.PersonRemoveBody{ID: p.ID}); err != nil {
		return err
	}
	return d.afterRemoval(ctx, p.Name)
}

// RevokeDevice revokes a device: an admin may revoke any, and a person
// their own other devices, signing with this device's key. Its person's
// containers are left alone. It then re-seals the environments that were
// sealed to the device.
func (d *Device) RevokeDevice(ctx context.Context, deviceID string) error {
	st, err := d.State()
	if err != nil {
		return err
	}
	dv, ok := st.Device(deviceID)
	if !ok {
		return fmt.Errorf("no current device %s", deviceID)
	}
	t, _ := d.Team()
	if dv.ID == t.Device {
		return errors.New("this is the device you're using; revoke it from another, or `displacer team leave`")
	}
	k, err := d.adminKey()
	if err != nil && dv.Person == t.Person {
		d.mu.Lock()
		k, err = d.key, nil
		d.mu.Unlock()
	}
	if err != nil {
		return err
	}
	if _, err := d.record(ctx, k, trust.KindDeviceRevoke, trust.DeviceRevokeBody{ID: dv.ID}, appendSend); err != nil {
		return err
	}
	return d.afterRemoval(ctx, "device "+dv.ID)
}
