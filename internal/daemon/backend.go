package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"time"

	"displacer.sh/displacer/internal/agentsetup"
	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/marks"
	"displacer.sh/displacer/internal/wire"
)

// Backend is what the routes the app's UI uses need: *Daemon has it, and
// so does the UI's demo world (internal/demo), which serves these same handlers
// over made-up state so the UI can be built and tested without a daemon.
// The socket's other routes are *Daemon's own; a route moves here when
// the UI needs it.
type Backend interface {
	StatusSource
	Snapshot() *Snapshot
	Stats() Stats
	RecentEvents(project string) []controller.Event
	Prefs() (Prefs, error)
	ChangePrefs(c PrefsChange) (Prefs, error)
	PlaceWith(ctx context.Context, id, svc, node string, o controller.PlaceOptions) (controller.PlaceResult, error)
	Fork(ctx context.Context, id, svc, node string) (controller.PlaceResult, error)
	Unfork(ctx context.Context, id, svc string) error
	Sync(ctx context.Context, id string) (controller.SyncResult, error)
	SetBase(ctx context.Context, id string, own, empty bool) (string, error)
	Home(ctx context.Context, id string, all, undo bool, o controller.HomeOptions) ([]controller.HomeResult, error)
	HomePlan(ctx context.Context, id string) (HomePlan, error)
	Logs(ctx context.Context, id, svc string, tail int) (string, error)
	TeamSummary() (device.Summary, error)
	WebMachines() ([]MachineView, error)
	// HostOf names a machine's host for its vendor mark ("hetzner",
	// "apple", …); "" when nothing says.
	HostOf(machine string) string
	// EdgeRates is an instance's traffic per caller and called service.
	EdgeRates(id string) map[[2]string]Rate
	// MapExtra is what the Map can't learn from statuses: none, on the
	// daemon; the demo world makes it up.
	MapExtra(project string) MapExtra
	// TeamDetail is the team in full: people, a join waiting, who waits
	// for approval (teamweb.go).
	TeamDetail(ctx context.Context) TeamDetail
	// Settings is the daemon's settings and env file; WriteSettings
	// changes the file (a variable set to "" is removed).
	Settings() SettingsState
	WriteSettings(set map[string]string) error
	// AgentSetup and SetUpAgents read and write a project's coding
	// agents' files (teamweb.go).
	AgentSetup(project string) (agentsetup.Status, bool)
	SetUpAgents(project string) ([]agentsetup.Change, error)
	// Adding and removing a team's machines (machinesweb.go).
	OfferMachine(ctx context.Context, name, addr, code string) (wire.EnrollOffer, error)
	ConfirmMachine(ctx context.Context, name string, tags []string) (device.MachineInfo, error)
	CancelMachine(name string)
	RemoveMachine(ctx context.Context, name string) error
	// AppUpdate is what the release channel offers the app at version
	// app, read again now when check is set (appupdate.go).
	AppUpdate(ctx context.Context, app string, check bool) AppUpdate
	// UpdateMachine asks a machine to update itself now (update.go).
	UpdateMachine(ctx context.Context, machine string, in MachineUpdateRequest) (MachineUpdate, error)
	// UpdateHub asks the joined hub to update itself now (hubupdate.go).
	UpdateHub(ctx context.Context, in MachineUpdateRequest) (MachineUpdate, error)
	// EventHistory is a page of past events (history.go).
	EventHistory(q HistoryQuery) (EventPage, error)
}

var _ Backend = (*Daemon)(nil)

// Snapshot is the daemon's snapshot of its instances' statuses.
func (d *Daemon) Snapshot() *Snapshot { return d.snap }

// SetBase switches a base between its team's base and the person's own;
// empty starts the own one with no data rather than a copy of main's.
func (d *Daemon) SetBase(ctx context.Context, id string, own, empty bool) (string, error) {
	c, err := d.controller(id)
	if err != nil {
		return "", err
	}
	return c.SetOwnBase(ctx, own, empty)
}

// MapExtra is none: the daemon doesn't know more than statuses say yet.
func (d *Daemon) MapExtra(string) MapExtra { return MapExtra{} }

// TeamSummary is the team this laptop is in.
func (d *Daemon) TeamSummary() (device.Summary, error) {
	if d.dev == nil {
		return device.Summary{}, errNoTeam
	}
	return d.dev.Summary()
}

// localHost is this computer's host mark key.
func localHost() string {
	if runtime.GOOS == "darwin" {
		return "apple"
	}
	return "linux"
}

// AsOfHeader carries when a status from the snapshot was read (RFC 3339).
const AsOfHeader = "Displacer-As-Of"

// Routes registers b's routes: the public /v1 routes the UI shares with
// the CLI, and the app's own under /app/v1.
func Routes(mux *http.ServeMux, b Backend) {
	get(mux, "/v1/info", func(*http.Request) (any, error) {
		in := b.Info()
		in.Host = localHost()
		for i, a := range in.Agents {
			if a.Host == "" {
				in.Agents[i].Host = b.HostOf(a.Name)
			}
		}
		in.CodingAgents = slices.Clone(in.CodingAgents)
		for i, c := range in.CodingAgents {
			if mark, name, ok := marks.Agent(c.Client, c.Title); ok {
				in.CodingAgents[i].Mark, in.CodingAgents[i].Name = mark, name
			}
		}
		return in, nil
	})
	machineRoutes(mux, b)
	updateRoutes(mux, b)
	hubUpdateRoutes(mux, b)
	mux.HandleFunc("GET /v1/stats", func(w http.ResponseWriter, r *http.Request) {
		last, _ := strconv.Atoi(r.URL.Query().Get("last"))
		writeJSON(w, b.Stats().Last(last), nil)
	})
	get(mux, "/v1/events/recent", func(r *http.Request) (any, error) {
		return b.RecentEvents(r.URL.Query().Get("project")), nil
	})
	prefsRoutes(mux, b)
	mux.HandleFunc("GET /v1/projects/{name}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("name")
		if r.URL.Query().Get("fresh") == "1" {
			st, err := b.Status(r.Context(), id)
			writeJSON(w, st, err)
			return
		}
		st, at, err := b.Snapshot().Status(r.Context(), id)
		if err == nil {
			w.Header().Set(AsOfHeader, at.UTC().Format(time.RFC3339Nano))
		}
		writeJSON(w, st, err)
	})
	projectPost(mux, "place", func(ctx context.Context, id string, req struct {
		Service, Placement            string
		Fresh, Own, Shared, KeepAside bool
	}) (any, error) {
		return b.PlaceWith(ctx, id, req.Service, req.Placement, controller.PlaceOptions{Fresh: req.Fresh, Own: req.Own, Shared: req.Shared, KeepAside: req.KeepAside})
	})
	projectPost(mux, "fork", func(ctx context.Context, id string, req struct{ Service, Placement string }) (any, error) {
		return b.Fork(ctx, id, req.Service, req.Placement)
	})
	projectPost(mux, "unfork", func(ctx context.Context, id string, req struct{ Service string }) (any, error) {
		return map[string]bool{"ok": true}, b.Unfork(ctx, id, req.Service)
	})
	mux.HandleFunc("POST /v1/projects/{name}/sync", func(w http.ResponseWriter, r *http.Request) {
		res, err := b.Sync(r.Context(), r.PathValue("name"))
		writeJSON(w, res, err)
	})
	projectPost(mux, "base", func(ctx context.Context, id string, req struct{ Own, Empty bool }) (any, error) {
		note, err := b.SetBase(ctx, id, req.Own, req.Empty)
		return map[string]string{"note": note}, err
	})
	post(mux, "/v1/home", func(ctx context.Context, req struct {
		Project, Scope   string
		All, Undo, Empty bool
	}) (any, error) {
		return b.Home(ctx, req.Project, req.All, req.Undo, controller.HomeOptions{Empty: req.Empty, Scope: req.Scope})
	})
	get(mux, "/v1/projects/{name}/home", func(r *http.Request) (any, error) {
		return b.HomePlan(r.Context(), r.PathValue("name"))
	})
	get(mux, "/v1/projects/{name}/logs", func(r *http.Request) (any, error) {
		tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
		out, err := b.Logs(r.Context(), r.PathValue("name"), r.URL.Query().Get("service"), tail)
		return map[string]string{"logs": out}, err
	})
	appRoutes(mux, b)
	mapRoutes(mux, b)
	projectsRoutes(mux, b)
	teamViewRoutes(mux, b)
	settingsRoutes(mux, b)
	historyRoutes(mux, b)
}

// projectPost registers POST /v1/projects/{name}/<action>, decoding its
// body into T.
func projectPost[T any](mux *http.ServeMux, action string, f func(ctx context.Context, id string, in T) (any, error)) {
	mux.HandleFunc("POST /v1/projects/{name}/"+action, func(w http.ResponseWriter, r *http.Request) {
		var in T
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeJSON(w, nil, err)
			return
		}
		out, err := f(r.Context(), r.PathValue("name"), in)
		writeJSON(w, out, err)
	})
}
