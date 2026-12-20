package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"displacer.sh/displacer/internal/agentsetup"
	"displacer.sh/displacer/internal/device"
)

// What the app's Settings read and do: the team as the socket API serves
// it, and a project's coding agent files. Backend carries the ones the
// app's routes need, so the demo world has them too.

// TeamDetail is the team this laptop is in, for Settings' Team and
// Account sections and the team switcher.
type TeamDetail struct {
	Summary device.Summary // zero before there is a team
	InTeam  bool
	// Personal: working solo. The team is this daemon's own, with its
	// control plane inside it, so nobody else can join it; the app shows
	// no team then. A team on a control plane is a team even before a
	// second person joins.
	Personal bool
	People   []PersonView
	// Joining is the join waiting for an admin's approval, if any.
	Joining *device.JoinRequest
	// Waiting is how many devices and machines wait for this admin's
	// approval; 0 for someone who isn't one.
	Waiting int
	// Control is where the team's control plane runs: "this Mac" when
	// it is the daemon's own.
	Control string
}

// people lists the team's current people.
func (d *Daemon) people() ([]PersonView, error) {
	st, err := d.dev.State()
	if err != nil {
		return nil, err
	}
	return PeopleOf(st), nil
}

// TeamDetail reads the team from the device. It reads no network except
// the waiting enrollments, which only an admin asks for, bounded by ctx.
func (d *Daemon) TeamDetail(ctx context.Context) TeamDetail {
	var t TeamDetail
	if d.dev == nil {
		return t
	}
	if req, ok := d.dev.PendingJoin(); ok {
		t.Joining = &req
	}
	t.InTeam = d.dev.InTeam()
	if !t.InTeam {
		return t
	}
	s, err := d.dev.Summary()
	if err != nil {
		return t
	}
	t.Summary, t.Personal = s, s.Control.Embedded
	if s.Control.Embedded {
		t.Control = "this Mac"
	} else {
		t.Control = s.Control.String()
	}
	t.People, _ = d.people()
	if s.Admin {
		if es, err := d.dev.Pending(ctx); err == nil {
			t.Waiting = len(es)
		}
	}
	return t
}

// LeaveTeam leaves the team, or cancels a join waiting for approval, as
// `displacer team leave` does. The certificate stays.
func (d *Daemon) LeaveTeam() error { return d.leaveTeam(LeaveRequest{}) }

// ForgetMachine removes a machine from the team, as `displacer machine rm`.
func (d *Daemon) ForgetMachine(ctx context.Context, name string) error {
	if d.dev == nil {
		return device.ErrNoTeam
	}
	return d.dev.RemoveMachine(ctx, name)
}

// AgentSetup is what a project's repository has of the files coding
// agents need (agentsetup), read without writing; ok is false when the
// project isn't registered or its repository can't be found. When the
// repository's agents are set up for another project, Other names it as
// people know it: the registered project there, else its directory.
func (d *Daemon) AgentSetup(project string) (agentsetup.Status, bool) {
	dir, ok := d.projectDir(project)
	if !ok {
		return agentsetup.Status{}, false
	}
	st, err := agentsetup.Check(dir)
	if st.Other != "" {
		root, _ := agentsetup.FindRoot(dir)
		st.Other = d.projectNameAt(filepath.Join(root, st.Other), st.Other)
	}
	return st, err == nil
}

// projectNameAt is the registered project whose compose file is in dir,
// or agentsetup.Place(rel) when none is.
func (d *Daemon) projectNameAt(dir, rel string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	for _, p := range d.projectDirs() {
		pd := p.Dir
		if r, err := filepath.EvalSymlinks(pd); err == nil {
			pd = r
		}
		if pd == dir {
			name, _, _ := strings.Cut(p.Name, ".")
			return name
		}
	}
	return agentsetup.Place(rel)
}

// SetUpAgents writes a project's coding agent files, as `displacer init
// --agents-only` does for the agents the repository already uses, and
// says which changed.
func (d *Daemon) SetUpAgents(project string) ([]agentsetup.Change, error) {
	dir, ok := d.projectDir(project)
	if !ok {
		return nil, errors.Join(ErrNotFound, errors.New("no project "+project))
	}
	root, dir := agentsetup.FindRoot(dir)
	return agentsetup.Apply(agentsetup.Options{Root: root, ProjectDir: dir})
}

// projectDir is a registered project's base directory.
func (d *Daemon) projectDir(project string) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, ok := d.projects[project]
	if !ok {
		return "", false
	}
	dir := filepath.Dir(p.file)
	if _, err := os.Stat(dir); err != nil {
		return "", false
	}
	return dir, true
}
