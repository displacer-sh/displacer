package daemon

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/trust"
)

// Extension adds routes to the daemon's socket API. The open core runs
// with none; a build with more to offer passes its own to Extend before
// Run. A route reaches the daemon only through Host.
type Extension func(h Host, mux *http.ServeMux)

// Host is what an Extension's routes may use of the daemon.
type Host interface {
	// Device is this laptop in its team.
	Device() *device.Device
	// LinkAll links to every machine and control plane the team has now.
	LinkAll()
	// ResolveControl finds the control plane at addr (host:port, or
	// hub:NAME through the joined hub). fp, if given, must be the
	// certificate it shows.
	ResolveControl(ctx context.Context, addr, fp string) (device.ControlRef, error)
	// EnsureTeam makes a team of one if this laptop has no team and its
	// user didn't leave one.
	EnsureTeam(ctx context.Context)
	// Joined tells the daemon its user joined a team, so it may make a
	// team of one again after they leave it.
	Joined()
	// Note records an event for the CLI, the app and the event log.
	Note(format string, args ...any)
	// HubPass is a one-time pass onto this laptop's hub for a teammate,
	// good until expires; nil when this laptop isn't on a hub.
	HubPass(ctx context.Context, expires time.Time) (*device.HubPass, error)
	// JoinHub puts this laptop on the hub a pass names.
	JoinHub(ctx context.Context, pass device.HubPass) error
}

// Extend adds exts' routes to the socket API Run serves.
func (d *Daemon) Extend(exts ...Extension) { d.exts = append(d.exts, exts...) }

// Device is this laptop in its team; nil before Run opens it.
func (d *Daemon) Device() *device.Device { return d.dev }

// LinkAll links to every machine and control plane the team has now.
func (d *Daemon) LinkAll() { d.linkAll() }

// EnsureTeam makes a team of one if this laptop has none and its user
// didn't leave one.
func (d *Daemon) EnsureTeam(ctx context.Context) { d.ensureTeam(ctx) }

// Joined forgets that the user left a team, so a restart may make a team
// of one again once they leave the one they joined.
func (d *Daemon) Joined() { _ = os.Remove(filepath.Join(TeamDir(d.cfg.Dir), leftMarker)) }

// Note records an event for the CLI, the app and the event log.
func (d *Daemon) Note(format string, args ...any) { d.note(format, args...) }

// Post registers a POST route on mux that decodes its JSON body into T
// and answers with f's result, as the daemon's own routes do.
func Post[T any](mux *http.ServeMux, pattern string, f func(ctx context.Context, in T) (any, error)) {
	post(mux, pattern, f)
}

// Get registers a GET route on mux that answers with f's result.
func Get(mux *http.ServeMux, pattern string, f func(r *http.Request) (any, error)) {
	get(mux, pattern, f)
}

// PeopleOf lists the team's current people in st, with their devices
// and whether they hold an admin key.
func PeopleOf(st *trust.State) []PersonView {
	out := []PersonView{}
	for _, p := range st.People() {
		if p.Removed {
			continue
		}
		v := PersonView{Person: p}
		for _, dv := range st.Devices() {
			if dv.Person == p.ID && !dv.Revoked {
				v.Devices++
			}
		}
		for _, a := range st.Admins() {
			v.Admin = v.Admin || a.Person == p.ID
		}
		out = append(out, v)
	}
	return out
}
