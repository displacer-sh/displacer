package device

import (
	"context"
	"fmt"
	"os"
	"time"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/trust"
)

// Summary is the team as `displacer team show` prints it.
type Summary struct {
	// Team is the team's ID, and Name its name.
	Team string `json:"team"`
	Name string `json:"name"`
	// Person, Identity and Role describe this device's person.
	Person   string `json:"person"`
	Identity string `json:"identity"`
	Role     string `json:"role"`
	// Device is this device's ID in the team.
	Device string `json:"device"`
	// People counts the team's current people.
	People int `json:"people"`
	// Machines names the team's machines.
	Machines []string `json:"machines"`
	// Control is where the team's control plane is.
	Control ControlRef `json:"control"`
	// Head is the seq of the last record in this device's log.
	Head uint64 `json:"head"`
	// Admin is set when this device's key is an admin key.
	Admin bool `json:"admin"`
	// Root is set when this device holds the team's root key.
	Root bool `json:"root"`
	// MinBuild is the oldest displacer the team accepts, "" for none.
	MinBuild string `json:"minBuild,omitempty"`
	// Build is this daemon's release.
	Build string `json:"build,omitempty"`
	// Blocked is set when the log stops at a record this build can't
	// read, which updating displacer fixes.
	Blocked string `json:"blocked,omitempty"`
}

// Summary describes the team this device is in, or returns [ErrNoTeam].
func (d *Device) Summary() (Summary, error) {
	st, err := d.State()
	if err != nil {
		return Summary{}, err
	}
	t, _ := d.Team()
	s := Summary{Team: t.Team, Name: st.TeamName(), Person: t.Person, Device: t.Device, Control: t.Control,
		Machines: []string{}, Admin: st.IsAdminKey(d.KeyID())}
	if p, ok := st.Person(t.Person); ok {
		s.Identity, s.Role = p.Identity, p.Role
	}
	for _, p := range st.People() {
		if !p.Removed {
			s.People++
		}
	}
	for _, m := range st.Machines() {
		s.Machines = append(s.Machines, m.Name)
	}
	s.Head, _ = st.Head()
	_, s.Root = d.rootKey()
	s.MinBuild, s.Build = st.MinBuild(), d.o.Build
	if l, err := d.teamLog(); err == nil {
		if b := l.Blocked(); b != nil {
			s.Blocked = b.Error()
		}
	}
	return s, nil
}

// SetMinBuild sets the oldest displacer release the team accepts ("" for
// none): control planes then refuse certificates to devices below it, and
// machines below it refuse sessions. Owners and admins only. It refuses a
// minimum above this device's own build, which would lock this device
// out at its next renewal.
func (d *Device) SetMinBuild(ctx context.Context, build string) error {
	if err := (trust.MinBuildBody{Build: build}).Validate(); err != nil {
		return err
	}
	if !trust.BuildAtLeast(d.o.Build, build) {
		return fmt.Errorf("%w; set it once this device is updated", trust.BuildBelowError("this device", d.o.Build, build))
	}
	_, err := d.adminRecord(ctx, trust.KindMinBuild, trust.MinBuildBody{Build: build})
	return err
}

// Rename signs a new name for the team. Owners and admins only. A build
// before [trust.TeamNameSince] stops reading the log at a team.name
// record, so it refuses until the team's minimum build is at least that.
func (d *Device) Rename(ctx context.Context, name string) error {
	if err := (trust.TeamNameBody{Name: name}).Validate(); err != nil {
		return err
	}
	st, err := d.State()
	if err != nil {
		return err
	}
	if name == st.TeamName() {
		return fmt.Errorf("the team is already named %s", name)
	}
	if !st.NamesReadable() {
		return fmt.Errorf("older displacer builds can't read a rename and would stop reading the team's log: "+
			"once every laptop and server runs %s or newer, run `displacer team min-build %s` and try again",
			trust.TeamNameSince, trust.TeamNameSince)
	}
	_, err = d.adminRecord(ctx, trust.KindTeamName, trust.TeamNameBody{Name: name})
	return err
}

// Policy returns the team's policy document as YAML.
func (d *Device) Policy() (string, error) {
	st, err := d.State()
	if err != nil {
		return "", err
	}
	return string(st.Policy()), nil
}

// SetPolicy replaces the team's policy with doc, which must parse. Admins
// only.
func (d *Device) SetPolicy(ctx context.Context, doc string) error {
	if _, err := policy.Parse([]byte(doc)); err != nil {
		return err
	}
	_, err := d.adminRecord(ctx, trust.KindPolicy, trust.PolicyBody{Document: doc})
	return err
}

// Leave forgets the team, or cancels a join waiting for approval: it
// stops the embedded control plane and deletes the device's directory,
// keys and log included. A new device key is made for whatever team comes
// next. It signs nothing: the team's log still names this device until an
// admin revokes it.
func (d *Device) Leave() error {
	d.joinMu.Lock()
	defer d.joinMu.Unlock()
	d.mu.Lock()
	// Forget the team before closing its control plane, so nothing
	// reaches a closed one through d.ctl meanwhile.
	e := d.ctl
	d.log, d.ctl, d.team, d.joining, d.joined = nil, nil, TeamFile{}, nil, nil
	for name, of := range d.offers {
		_ = of.peer.Close()
		delete(d.offers, name)
	}
	d.mu.Unlock()
	if e != nil {
		e.close()
	}
	if err := os.RemoveAll(d.o.Dir); err != nil {
		return err
	}
	if err := os.MkdirAll(d.o.Dir, 0o700); err != nil {
		return err
	}
	key, err := trust.LoadOrCreateKey(d.path(deviceKeyFile))
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.key, d.log, d.ctl, d.team, d.joining, d.joined = key, nil, nil, TeamFile{}, nil, nil
	d.cert, d.certAt = trust.Cert{}, time.Time{}
	close(d.teamGen)
	d.teamGen = make(chan struct{})
	return nil
}
