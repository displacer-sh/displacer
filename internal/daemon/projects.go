package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/instance"
)

// project is a registered project. ctl is nil until it has loaded.
type project struct {
	name   string
	file   string
	remote string // peer reference given at registration, may be empty
	// state is starting, up or stopping; a failed start is removed, except
	// a restore, which waits: ctl is nil and why says what for.
	state string
	why   string
	ctl   *controller.Controller
}

// ErrNotFound is a project, instance or machine that isn't there. The
// socket API answers it with 404.
var ErrNotFound = errors.New("no such project")

// Up registers the compose file's instance and brings it up: the base of a
// project, or an overlay when the file is in a linked git worktree. An
// overlay needs its base to be up. If the instance is already up from the
// same file, Up reloads it: the compose file and .displacer.yaml are read
// again and only what changed starts again (controller.Reload).
func (d *Daemon) Up(ctx context.Context, file, remoteRef string, reset bool) (controller.Status, error) {
	return d.up(ctx, file, remoteRef, upOptions{reset: reset, reload: true})
}

// upOptions are how up treats an instance. reset ignores saved
// placements; home starts services placed on servers that don't answer
// on this machine instead (controller.Deps.Home); reload applies the files
// to an instance that's already up, which only someone's own `up` asks
// for: the daemon's own starts (restore, discovery) never change what runs.
type upOptions struct {
	reset, home, reload bool
}

// start is up for the daemon's own starts: an instance already up is
// returned as it is.
func (d *Daemon) start(ctx context.Context, file, remoteRef string) (controller.Status, error) {
	return d.up(ctx, file, remoteRef, upOptions{})
}

// up registers and brings up the instance in file, as o says. A start that
// fails is forgotten again. Bring-up runs on the daemon's context, so a
// client that disconnects midway doesn't leave a half-started project
// behind.
func (d *Daemon) up(ctx context.Context, file, remoteRef string, o upOptions) (controller.Status, error) {
	ident, proj, err := instance.Resolve(file)
	if err != nil {
		if id := d.runningFrom(file); id != "" {
			return controller.Status{}, fmt.Errorf("%w\n%s keeps running as it was", err, id)
		}
		return controller.Status{}, err
	}
	id := ident.ID()
	d.unsuppress(proj.File)
	d.mu.Lock()
	delete(d.unloadable, proj.File) // it loads now: from here it's an ordinary project
	if p := d.projects[id]; p != nil && p.state != "waiting" {
		d.mu.Unlock()
		if p.file != proj.File {
			return controller.Status{}, fmt.Errorf("%s is already running from %s", id, p.file)
		}
		st, err := d.waitUp(ctx, id)
		if err != nil || !o.reload {
			return st, err
		}
		return d.reload(ctx, id, ident, proj)
	}
	p := &project{name: id, file: proj.File, remote: remoteRef, state: controller.StateStarting}
	d.projects[id] = p
	d.mu.Unlock()
	d.lifecycle(id, controller.StateStarting, "starting "+id)

	fail := func(err error) (controller.Status, error) {
		d.mu.Lock()
		delete(d.projects, id)
		d.mu.Unlock()
		d.lifecycle(id, controller.StateFailed, "up failed: "+err.Error())
		return controller.Status{}, err
	}

	var base *controller.Controller
	if ident.IsOverlay() {
		if _, err := d.waitUp(ctx, ident.Project); err != nil {
			return fail(fmt.Errorf("worktree overlay %s needs its base running first: run `displacer up` in %s",
				id, filepath.Dir(ident.BaseFile)))
		}
		if base, err = d.controller(ident.Project); err != nil {
			return fail(err)
		}
	}
	ctl, err := d.newController(p, ident, proj, remoteRef, base, o)
	if err != nil {
		return fail(err)
	}
	if err := ctl.Up(d.ctx); err != nil {
		tctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		ctl.Down(tctx)
		cancel()
		return fail(err)
	}
	d.mu.Lock()
	p.state = controller.StateUp
	d.mu.Unlock()
	d.saveRegistry()
	d.sweepAfterUp(ctl)
	d.sweepBuilds(ctl)
	d.settleOwed(ctl)
	d.warmProject(id)
	return ctl.Status(ctx), nil
}

// newController makes p's controller, with its defaults and roles and the
// node "remote" means. When nothing names that node and it's the team's
// only machine, p remembers it: adding a second one later mustn't change
// it, or leave a restart unable to say which one it is.
func (d *Daemon) newController(p *project, ident instance.Identity, proj *compose.Project, remoteRef string,
	base *controller.Controller, o upOptions,
) (*controller.Controller, error) {
	defs, roles, err := instanceDefaults(ident, proj)
	if err != nil {
		return nil, err
	}
	remote, noRemote, err := d.remoteNode(remoteRef, proj.Remote, roles[defaults.Remote], base)
	if err != nil {
		return nil, err
	}
	if remoteRef == "" && proj.Remote == "" && roles[defaults.Remote] == "" && base == nil && remote != "" {
		d.mu.Lock()
		p.remote = remote
		d.mu.Unlock()
	}
	ctl := controller.New(controller.Deps{Project: proj, Identity: ident, Base: base, Nodes: nodes{d},
		Remote: remote, NoRemote: noRemote, Reset: o.reset, Defaults: defs, Roles: d.resolveRoles(roles), Home: o.home, Former: d.former,
		TemplateMaxAge: d.cfg.Daemon.DBTemplateMaxAge, OnEvent: d.publish, Log: d.log, RouterPort: d.routerPort(), DetectSlots: d.detecting})
	d.mu.Lock()
	p.ctl = ctl
	d.mu.Unlock()
	return ctl, nil
}

// reload applies an instance's compose file and .displacer.yaml, read
// again, to the instance that runs. A file that doesn't load changes
// nothing. It runs on the daemon's context, as a bring-up does, so a
// client that goes away doesn't leave a service half restarted.
func (d *Daemon) reload(ctx context.Context, id string, ident instance.Identity, proj *compose.Project) (controller.Status, error) {
	ctl, err := d.controller(id)
	if err != nil {
		return controller.Status{}, err
	}
	defs, roles, err := instanceDefaults(ident, proj)
	if err != nil {
		return controller.Status{}, fmt.Errorf("%w\n%s keeps running as it was", err, id)
	}
	if _, err := ctl.Reload(d.ctx, proj, defs, d.resolveRoles(roles)); err != nil {
		return controller.Status{}, err
	}
	d.saveRegistry()
	d.warmProject(id)
	return ctl.Status(ctx), nil
}

// runningFrom is the instance that runs from file, "" if none does.
func (d *Daemon) runningFrom(file string) string {
	if abs, err := filepath.Abs(file); err == nil {
		file = abs
	}
	if r, err := filepath.EvalSymlinks(file); err == nil {
		file = r
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for id, p := range d.projects {
		if p.file == file && p.ctl != nil {
			return id
		}
	}
	return ""
}

// waitUp waits for a project that another request (or a restore after a
// restart) is already starting.
func (d *Daemon) waitUp(ctx context.Context, name string) (controller.Status, error) {
	for {
		d.mu.Lock()
		p := d.projects[name]
		state := ""
		var ctl *controller.Controller
		if p != nil {
			state, ctl = p.state, p.ctl
		}
		d.mu.Unlock()
		switch {
		case p == nil:
			return controller.Status{}, fmt.Errorf("%s is not running", name)
		case state == "up":
			return ctl.Status(ctx), nil
		case state != "starting":
			return controller.Status{}, fmt.Errorf("project %q is %s", name, state)
		}
		select {
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
			return controller.Status{}, ctx.Err()
		}
	}
}

// controller is the controller of instance name, once it has loaded.
func (d *Daemon) controller(name string) (*controller.Controller, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.projects[name]
	if p == nil {
		return nil, fmt.Errorf("%w %q", ErrNotFound, name)
	}
	if p.ctl == nil {
		return nil, fmt.Errorf("project %q is %s", name, p.state)
	}
	return p.ctl, nil
}
