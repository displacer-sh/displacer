package daemon

import (
	"context"
	"slices"

	"displacer.sh/displacer/internal/controller"
)

// The methods here are the daemon's control API for clients in the same
// process, such as the demo world and the routes Backend serves. They do
// what the socket handlers do, with the same errors, so the two never
// disagree.

// Status is a running instance's status.
func (d *Daemon) Status(ctx context.Context, id string) (controller.Status, error) {
	c, err := d.controller(id)
	if err != nil {
		return controller.Status{}, err
	}
	return c.Status(ctx), nil
}

// Place moves (or redeploys) a service of an instance to a node.
func (d *Daemon) Place(ctx context.Context, id, svc, placement string) (controller.PlaceResult, error) {
	c, err := d.controller(id)
	if err != nil {
		return controller.PlaceResult{}, err
	}
	return c.Place(ctx, svc, placement)
}

// PlaceWith is Place with options, such as Own and Shared for a service
// the project shares with a team.
func (d *Daemon) PlaceWith(ctx context.Context, id, svc, placement string, o controller.PlaceOptions) (controller.PlaceResult, error) {
	c, err := d.controller(id)
	if err != nil {
		return controller.PlaceResult{}, err
	}
	return c.PlaceWith(ctx, svc, placement, o)
}

// SetOwnBase switches a base between its team's base and the person's own.
// Going own copies main's data, as the CLI does without --empty.
func (d *Daemon) SetOwnBase(ctx context.Context, id string, own bool) (string, error) {
	c, err := d.controller(id)
	if err != nil {
		return "", err
	}
	return c.SetOwnBase(ctx, own, false)
}

// Fork runs an overlay's own copy of a service.
func (d *Daemon) Fork(ctx context.Context, id, svc, placement string) (controller.PlaceResult, error) {
	c, err := d.controller(id)
	if err != nil {
		return controller.PlaceResult{}, err
	}
	return c.Fork(ctx, svc, placement)
}

// Unfork returns an overlay's service to the base's copy.
func (d *Daemon) Unfork(ctx context.Context, id, svc string) error {
	c, err := d.controller(id)
	if err != nil {
		return err
	}
	return c.Unfork(ctx, svc)
}

// Sync applies an overlay's suggestions.
func (d *Daemon) Sync(ctx context.Context, id string) (controller.SyncResult, error) {
	c, err := d.controller(id)
	if err != nil {
		return controller.SyncResult{}, err
	}
	return c.Sync(ctx)
}

// Logs is a service's recent output, wherever it runs.
func (d *Daemon) Logs(ctx context.Context, id, svc string, tail int) (string, error) {
	c, err := d.controller(id)
	if err != nil {
		return "", err
	}
	return c.Logs(ctx, svc, tail)
}

// Subscribe streams events (of one instance, or all when project is empty)
// until the returned func is called. A slow reader misses events rather
// than holding the daemon up.
func (d *Daemon) Subscribe(project string) (<-chan controller.Event, func()) {
	return d.subscribe(project)
}

// RecentEvents is the daemon's backlog of events, oldest first: those of
// one instance, or all of them when project is empty.
func (d *Daemon) RecentEvents(project string) []controller.Event {
	d.mu.Lock()
	defer d.mu.Unlock()
	if project == "" {
		return slices.Clone(d.events)
	}
	var out []controller.Event
	for _, e := range d.events {
		if e.Project == project {
			out = append(out, e)
		}
	}
	return out
}

// Attach runs fn on the daemon's context once its control socket is up,
// and waits for it on shutdown. It is for servers that live as long as the
// daemon. Call it before Run.
func (d *Daemon) Attach(name string, fn func(ctx context.Context) error) {
	d.attached = append(d.attached, attachment{name, fn})
}

// attachment is a server added with Attach.
type attachment struct {
	name string
	fn   func(ctx context.Context) error
}

// startAttached runs every attachment in a goroutine the daemon waits for.
// One that fails before the daemon stops is noted.
func (d *Daemon) startAttached(ctx context.Context) {
	for _, a := range d.attached {
		d.goTracked(func() {
			if err := a.fn(ctx); err != nil && ctx.Err() == nil {
				d.note("%s stopped: %v", a.name, err)
			}
		})
	}
}
