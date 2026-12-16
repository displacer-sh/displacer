package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/instance"
)

// Going home: `displacer offline` brings a project and its worktrees'
// overlays to this machine, whether or not their servers answer, and
// `displacer online` sends them back. A project that couldn't be restored
// after a restart (say its server is out of reach) waits. It stays
// registered, comes up by itself when a server links up, and `offline`
// starts it here instead.

// wait keeps a registration that couldn't be restored, as a waiting
// project. One whose compose file is gone has nothing to wait for. One
// whose file is there but doesn't load (a change it refuses, a typo) is
// kept registered as it was, so it comes back once the file loads, at the
// next start or `up`, rather than being forgotten.
func (d *Daemon) wait(r registration, why error) {
	ident, _, err := instance.Resolve(r.File)
	if err != nil {
		if _, serr := os.Stat(r.File); serr == nil {
			d.mu.Lock()
			d.unloadable[r.File] = r
			d.mu.Unlock()
			d.saveRegistry()
		}
		return
	}
	id := ident.ID()
	d.mu.Lock()
	added := d.projects[id] == nil
	if added {
		d.projects[id] = &project{name: id, file: r.File, remote: r.Remote, state: controller.StateWaiting, why: why.Error()}
	}
	d.mu.Unlock()
	d.saveRegistry()
	if added {
		d.lifecycle(id, controller.StateWaiting, id+" is waiting: "+why.Error())
	}
}

// waiting is every waiting registration, bases first.
func (d *Daemon) waiting() []registration {
	d.mu.Lock()
	defer d.mu.Unlock()
	var bases, overlays []registration
	for _, p := range d.projects {
		if p.state != "waiting" {
			continue
		}
		r := registration{File: p.file, Remote: p.remote}
		if strings.Contains(p.name, ".") {
			overlays = append(overlays, r)
		} else {
			bases = append(bases, r)
		}
	}
	return append(bases, overlays...)
}

// retryWaiting tries the waiting registrations again: a server came back.
func (d *Daemon) retryWaiting(ctx context.Context) {
	for _, r := range d.waiting() {
		if _, err := d.start(ctx, r.File, r.Remote); err != nil {
			d.wait(r, err)
			continue
		}
		d.note("%s is up again", r.File)
	}
}

// settleOwed tidies, in the background, the connected nodes ctl owes.
func (d *Daemon) settleOwed(ctl *controller.Controller) {
	for _, n := range ctl.Owed() {
		if d.nodeConnected(n) {
			d.goTracked(func() { ctl.Settle(d.ctx, n) })
		}
	}
}

// nodeBack runs when node n links up: every instance tidies what it owes
// n, and waiting projects try again.
func (d *Daemon) nodeBack(n string) {
	d.mu.Lock()
	var ctls []*controller.Controller
	for _, p := range d.projects {
		if p.ctl != nil && p.state == "up" {
			ctls = append(ctls, p.ctl)
		}
	}
	d.mu.Unlock()
	for _, c := range ctls {
		c.Settle(d.ctx, n)
	}
	d.retryWaiting(d.ctx)
}

// nodeConnected says whether the link to node n is up.
func (d *Daemon) nodeConnected(n string) bool {
	d.links.mu.Lock()
	defer d.links.mu.Unlock()
	return d.links.up[n]
}

// Home brings instances to this machine (or, with undo, sends them back):
// instance id's project, its base and the worktree overlays o.Scope names
// (see HomePlan), or with all every project. Bases go first: overlays
// lean on them.
func (d *Daemon) Home(ctx context.Context, id string, all, undo bool, o controller.HomeOptions) ([]controller.HomeResult, error) {
	targets, err := d.homeTargets(id, all)
	if err != nil {
		return nil, err
	}
	if !all {
		if targets, err = scoped(targets, id, o.Scope); err != nil {
			return nil, err
		}
	}
	var out []controller.HomeResult
	for _, t := range targets {
		d.mu.Lock()
		p := d.projects[t]
		var ctl *controller.Controller
		state, pfile, remote := "", "", ""
		if p != nil {
			ctl, state, pfile, remote = p.ctl, p.state, p.file, p.remote
		}
		d.mu.Unlock()
		switch {
		case state == "waiting" && undo:
			out = append(out, controller.HomeResult{Instance: t, Failed: []controller.HomeFailure{{Error: "not running: " + p.why}}})
		case state == "waiting":
			res := controller.HomeResult{Instance: t}
			if _, err := d.up(ctx, pfile, remote, upOptions{home: true}); err != nil {
				res.Failed = append(res.Failed, controller.HomeFailure{Error: err.Error()})
			} else if c, err := d.controller(t); err == nil {
				res.Moved = c.CameHome()
			}
			out = append(out, res)
		case state == "up" && undo:
			out = append(out, ctl.Return(ctx))
		case state == "up":
			out = append(out, ctl.HomeWith(ctx, o))
		default:
			out = append(out, controller.HomeResult{Instance: t, Failed: []controller.HomeFailure{{Error: "project is " + state}}})
		}
	}
	return out, nil
}

// homeTargets is the instances Home works on, bases first.
func (d *Daemon) homeTargets(id string, all bool) ([]string, error) {
	project, _, _ := strings.Cut(id, ".")
	d.mu.Lock()
	defer d.mu.Unlock()
	var bases, overlays []string
	for id := range d.projects {
		base, _, isOverlay := strings.Cut(id, ".")
		if !all && base != project {
			continue
		}
		if isOverlay {
			overlays = append(overlays, id)
		} else {
			bases = append(bases, id)
		}
	}
	if len(bases)+len(overlays) == 0 {
		if all {
			return nil, errors.New("no projects are registered")
		}
		return nil, fmt.Errorf("%w %q: run `displacer up` first", ErrNotFound, project)
	}
	sort.Strings(bases)
	sort.Strings(overlays)
	return append(bases, overlays...), nil
}
