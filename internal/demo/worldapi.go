package demo

import (
	"context"

	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/daemon"
)

// World is a demo world's state as the daemon would report it: a scenario
// from [Open]. [Backend] serves it over the daemon's socket handlers. The
// optional interfaces below add the pages' other sources, and a world
// that lacks one gets the empty answer.
type World interface {
	Info() daemon.Info
	Status(ctx context.Context, id string) (controller.Status, error)
	Place(ctx context.Context, id, svc, node string) (controller.PlaceResult, error)
	PlaceWith(ctx context.Context, id, svc, node string, o controller.PlaceOptions) (controller.PlaceResult, error)
	SetOwnBase(ctx context.Context, id string, own bool) (string, error)
	Fork(ctx context.Context, id, svc, node string) (controller.PlaceResult, error)
	Unfork(ctx context.Context, id, svc string) error
	Sync(ctx context.Context, id string) (controller.SyncResult, error)
	Home(ctx context.Context, id string, all, undo bool, o controller.HomeOptions) ([]controller.HomeResult, error)
	HomePlan(ctx context.Context, id string) (daemon.HomePlan, error)
	Logs(ctx context.Context, id, svc string, tail int) (string, error)
	Subscribe(project string) (<-chan controller.Event, func())
	RecentEvents(project string) []controller.Event
	Stats() daemon.Stats
	EdgeRates(id string) map[[2]string]daemon.Rate
}

// teamSource is a world with a team; without one it is Personal.
type teamSource interface {
	WebTeam() daemon.WebTeam
}

// pinSource is a world's pinned projects, in their order.
type pinSource interface {
	Pinned() []string
}

// hostSource names a machine's host for its vendor mark (apple, hetzner,
// digitalocean, ...).
type hostSource interface {
	HostOf(machine string) string
}
