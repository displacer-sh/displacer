package device

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v4"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
)

// CreateOptions name a new team and its owner.
type CreateOptions struct {
	// Name is the team's name.
	Name string
	// Identity is the owner's email or github:login. Create trims and
	// lowercases it.
	Identity string
	// PersonName is the owner's name. Create uses the identity when it's
	// empty.
	PersonName string
	// Control is a control plane that runs elsewhere. nil runs one inside
	// this daemon, making a team of one.
	Control *ControlRef
}

// ErrInTeam is returned by Create and StartJoin when this device is in a
// team already.
var ErrInTeam = errors.New("this device is already in a team; `displacer team leave` leaves it first")

// Create makes a team with this device's person as its owner. It makes a
// root key and signs the team's first records: the team, the owner, this
// device, its admin key (the device key), the control plane's key and the
// default policy, each appended through the control plane. A failed Create
// removes what it left. Failing to get the first certificate afterwards
// is only logged, since the device asks again soon. A device in an
// untouched team of one (the daemon makes one on its first start) leaves
// it first, as StartJoin does. One in any other team gets [ErrInTeam].
func (d *Device) Create(ctx context.Context, co CreateOptions) error {
	if d.InTeam() && !d.Untouched() {
		return ErrInTeam
	}
	if d.InTeam() {
		st, _ := d.State()
		left := st.TeamName()
		if err := d.Leave(); err != nil {
			return err
		}
		d.o.Log.Info("left the untouched team of one to create another", "team", left)
	}
	co.Identity = strings.ToLower(strings.TrimSpace(co.Identity))
	if !trust.ValidIdentity(co.Identity) {
		return fmt.Errorf("identity %q is not an email or github:login", co.Identity)
	}
	if co.PersonName == "" {
		co.PersonName = co.Identity
	}
	ref, e, err := d.createControl(ctx, co.Control)
	if err != nil {
		return err
	}
	t, l, err := d.bootstrap(ctx, co, ref, e)
	if err != nil {
		d.undoCreate(e)
		return err
	}
	if err := d.setTeam(t, l, e); err != nil {
		d.undoCreate(e)
		return err
	}
	d.o.Log.Info("team created", "team", t.Team, "name", co.Name, "control", ref.String())
	if _, err := d.RenewCert(ctx); err != nil {
		d.o.Log.Warn("certificate", "err", err)
	}
	return nil
}

// createControl opens a new embedded control plane, or names the remote
// one. It deletes any control/ an earlier failed try left, so the new
// team's control plane starts empty.
func (d *Device) createControl(ctx context.Context, remote *ControlRef) (ControlRef, *embedded, error) {
	if remote != nil {
		return *remote, nil, nil
	}
	_ = os.RemoveAll(d.path(controlDir))
	e, err := openEmbedded(ctx, d.path(controlDir), d.o)
	if err != nil {
		return ControlRef{}, nil, err
	}
	return ControlRef{Embedded: true}, e, nil
}

// undoCreate removes what a failed Create left here.
func (d *Device) undoCreate(e *embedded) {
	if e != nil {
		e.close()
		_ = os.RemoveAll(d.path(controlDir))
	}
	_ = os.Remove(d.path(logFile))
	_ = os.Remove(d.path(rootKeyFile))
}

// bootstrap signs and appends the team's first records, and writes them
// to a new log.
func (d *Device) bootstrap(ctx context.Context, co CreateOptions, ref ControlRef, e *embedded) (TeamFile, *teamlog.Log, error) {
	c, err := d.callerFor(ctx, ref, e)
	if err != nil {
		return TeamFile{}, nil, err
	}
	info, err := c.Info(ctx, "")
	if err != nil {
		return TeamFile{}, nil, fmt.Errorf("control plane: %w", err)
	}
	_ = os.Remove(d.path(logFile))
	_ = os.Remove(d.path(rootKeyFile))
	root, err := trust.LoadOrCreateKey(d.path(rootKeyFile))
	if err != nil {
		return TeamFile{}, nil, err
	}
	team, person, dev, err := newIDs()
	if err != nil {
		return TeamFile{}, nil, err
	}
	doc, err := yaml.Marshal(policy.Default())
	if err != nil {
		return TeamFile{}, nil, err
	}
	d.mu.Lock()
	key := d.key
	d.mu.Unlock()
	steps := []struct {
		k    trust.Key
		kind string
		body any
	}{
		{root, trust.KindTeam, trust.TeamBody{Name: co.Name, Root: root.Public()}},
		{root, trust.KindPersonAdd, trust.PersonAddBody{ID: person, Name: co.PersonName, Identity: co.Identity, Role: trust.RoleOwner}},
		{root, trust.KindDeviceAdd, trust.DeviceAddBody{ID: dev, Person: person, Key: key.Public(), TLS: d.TLS(), Name: d.o.Name}},
		{root, trust.KindAdminAdd, trust.AdminBody{Person: person, Key: key.Public()}},
		{key, trust.KindControlKey, trust.ControlKeyBody{Key: info.Key}},
		{key, trust.KindPolicy, trust.PolicyBody{Document: string(doc)}},
	}
	l, err := teamlog.Open(d.path(logFile))
	if err != nil {
		return TeamFile{}, nil, err
	}
	for _, s := range steps {
		if _, err := signAppend(ctx, c, l, team, s.k, s.kind, s.body, d.o.Now()); err != nil {
			return TeamFile{}, nil, fmt.Errorf("create team: %s: %w", s.kind, err)
		}
	}
	return TeamFile{Team: team, Person: person, Device: dev, Control: ref}, l, nil
}

// newIDs makes random IDs for a new team, its owner and this device.
func newIDs() (team, person, dev string, err error) {
	if team, err = trust.NewID(); err != nil {
		return
	}
	if person, err = trust.NewID(); err != nil {
		return
	}
	dev, err = trust.NewID()
	return
}

// bootstrapKinds are the records Create makes, in order.
var bootstrapKinds = []string{trust.KindTeam, trust.KindPersonAdd, trust.KindDeviceAdd,
	trust.KindAdminAdd, trust.KindControlKey, trust.KindPolicy}

// Untouched reports whether this device's team is a team of one that was
// never used: its control plane runs here, this device holds the root
// key, no machine is being added, and the log has only the records Create
// made (no machines, environments, people or policy changes). StartJoin
// leaves such a team without asking.
func (d *Device) Untouched() bool {
	t, ok := d.Team()
	if !ok || !t.Control.Embedded {
		return false
	}
	if _, root := d.rootKey(); !root {
		return false
	}
	d.mu.Lock()
	offering := len(d.offers) > 0
	d.mu.Unlock()
	l, err := d.teamLog()
	if err != nil || offering {
		return false
	}
	recs := l.Since(0, 0)
	if len(recs) != len(bootstrapKinds) {
		return false
	}
	for i, r := range recs {
		if r.Kind != bootstrapKinds[i] {
			return false
		}
	}
	return true
}
