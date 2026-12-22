package controller

import (
	"log/slog"
	"net"
	"sync"
	"time"

	"displacer.sh/displacer/internal/compose"
	"displacer.sh/displacer/internal/defaults"
	"displacer.sh/displacer/internal/hold"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/wire"
)

// Deps is what a controller needs from the daemon that owns it.
type Deps struct {
	Project  *compose.Project
	Identity instance.Identity
	Base     *Controller // the base's controller, for an overlay
	Nodes    Nodes       // every node, by name; shared by every project
	Remote   string      // the node the "remote" placement means; "" if none
	NoRemote string      // when Remote is "": why (no agent, or several)
	Reset    bool        // ignore saved placements
	// Defaults is the checkout's .displacer.yaml, nil if it has none: the
	// project's for a base, the worktree's for an overlay (defaults.go).
	Defaults *defaults.File
	// Roles maps the roles the defaults name to node names; a base's only,
	// since an overlay uses its base's.
	Roles map[string]string
	// Home starts services placed on servers that don't answer on this
	// machine instead, as `displacer offline` would have (home.go).
	Home bool
	// Former are names this machine ran as before it was renamed: a
	// placement that names one means this machine (daemon/nodename.go).
	Former []string
	// TemplateMaxAge is how old a base database's snapshot may be when an
	// overlay's copy is made from it; older ones are refreshed first.
	TemplateMaxAge time.Duration
	OnEvent        func(Event) // called for every event (the daemon's event stream)
	Log            *slog.Logger
	// RouterPort is the host router's port, for URLs in the env file; 0
	// when there is no router.
	RouterPort int
	// Env contributes lines to the instance's env file (see envfile.go).
	Env []EnvContributor
	// DetectSlots, shared by every instance, bounds how many overlays run
	// change detection at once (detect.go); nil for no bound.
	DetectSlots chan struct{}
}

// Controller owns one project's placements, host routes and events. The
// daemon owns the connections; a controller only uses them.
type Controller struct {
	srcs  sources // copies of source on other nodes (source.go)
	proj  *compose.Project
	ident instance.Identity
	id    string      // runtime name: "<project>" or "<project>.<instance>"
	base  *Controller // set for an overlay
	// leftoverWait is how long a failed move keeps trying to undo itself:
	// the receiving side may hold its partial copy a moment longer, and
	// the link to the source may be coming back.
	leftoverWait time.Duration
	nodes        Nodes
	remote       string // what "remote" means
	// Going home (home.go, reach.go): nodes found not answering, nodes owed changes
	// made while they couldn't be reached, and where each service that came
	// to this machine came from.
	down map[string]bool
	owed map[string]bool
	away map[string]Away
	// leftovers are partial copies of volumes a failed move couldn't
	// remove, by node (see state.Leftovers).
	leftovers map[string][]string
	// noRemote is why remote is "", for the error of a service placed there.
	noRemote string
	reset    bool
	defaults *defaults.File
	roles    map[string]string
	origin   map[string]origin // service -> its default placement, and where it came from
	home     bool              // see Deps.Home
	former   []string          // see Deps.Former
	// templateMaxAge: see Deps.TemplateMaxAge.
	templateMaxAge time.Duration
	onEvent        func(Event)
	log            *slog.Logger

	changes     detectCache   // an overlay's change reports (detect.go)
	detectSlots chan struct{} // see Deps.DetectSlots
	remoteCan   capsCache     // what remote can run (capable.go)

	routerPort int
	envMu      sync.Mutex // serializes env file writes; guards env and envUp
	env        []EnvContributor
	envUp      bool // the env file exists and is kept current

	placeMu sync.Mutex // serializes placement changes

	// phase is "starting" during Up, "stopping" from Down on, else ""
	// (up). Guarded by mu.
	phase string

	mu        sync.RWMutex
	placement map[string]string       // service -> node name
	busy      map[string]string       // service -> "moving to devbox" etc.
	gates     map[string]*hold.Gate   // service -> its host routes' gate, held while it moves with its data
	routes    map[string]net.Listener // "svc:port" -> host listener
	// routesStarted: startRoutes has run, so a base's published port
	// missing from routes is one it couldn't bind.
	routesStarted bool
	events        []Event
	running       map[string]bool   // "node/svc" -> real container started
	foreign       map[string]bool   // "node/svc" -> a container from a newer displacer holds it: left alone
	applied       map[string]string // "node/svc" -> proxy target it was created with
	used          map[string]bool   // nodes the instance has containers on
	// ports are the ports each service's container reported where it
	// runs: its compose file's and its image's (ports.go).
	ports map[string][]int

	// base only
	overlays map[*Controller]bool
	dbMu     sync.Mutex // serializes creating overlays' databases on its servers

	// base only: database service -> the team's server it uses (shared.go);
	// Team "" when it runs as the owner's own.
	sharedMu sync.Mutex
	shared   map[string]wire.SharedServer
	// base only: database services marked share: team that this person
	// runs their own server for instead (`team own`; own.go). Saved.
	own map[string]bool
	// base only: the team's base it joined (teambase.go), the services
	// that are the team's, and whether this person runs their own base
	// instead (saved). Guarded by mu.
	team     teamJoin
	teamSvcs map[string]bool
	ownBase  bool

	// overlay only: database service -> the overlay's database on the
	// base's server, once created
	dbs map[string]string
	// dbRefs is what clients write for each of dbs (datastore.Store.Ref),
	// learned from Create since the daemon started; not saved.
	dbRefs map[string]string

	// needs are the services someone said they are working on (need.go),
	// and pressure this machine's latest load (advice.go). Guarded by mu.
	needs    map[string]Need
	pressure Pressure

	// adopting is set by up for the reconcile that follows: it keeps the
	// containers already running as planned (adopt.go). Callers hold placeMu.
	adopting bool
	// atUp is set by up for the reconcile that follows: a service still
	// unhealthy when its wait runs out is left running there unless
	// something needs it healthy (startreals.go). A move's or a sync's
	// reconcile fails instead. Callers hold placeMu.
	atUp bool
	// survey is what each node answered for the instance in that
	// reconcile (surveyAtUp), for adopt. Callers hold placeMu.
	survey map[string][]wire.ContainerState

	// overlay only
	forks     map[string]bool   // services this overlay runs itself
	pinned    map[string]bool   // services explicitly unforked: Sync leaves them be
	built     map[string]string // forked service -> fingerprint of its inputs when built
	hostPorts map[string]int    // "svc:port" -> allocated host port
}

// Event is one thing that happened to an instance, for the daemon's event
// stream and its log on disk. Message is always set. The other fields say
// what it was about, where they can.
type Event struct {
	Time    time.Time `json:"time"`
	Project string    `json:"project,omitempty"`
	Message string    `json:"message"`
	// State is set on an instance's lifecycle events: "starting", "up",
	// "stopping", "down", "waiting" or "failed". Clients re-read the
	// daemon's state on any event; State lets them tell these apart.
	State string `json:"state,omitempty"`
	// What the event is about (eventchange.go). All are optional: logs
	// from before them have only the words, and Upgrade reads what it can
	// from those. Project is the instance's ID.
	Kind     string `json:"kind,omitempty"`    // Kind*
	Service  string `json:"service,omitempty"` // the service it is about
	From     string `json:"from,omitempty"`    // the machine it left
	To       string `json:"to,omitempty"`      // the machine it is on, or going to
	Agent    string `json:"agent,omitempty"`   // the coding agent's name, as it gave it
	Outcome  string `json:"outcome,omitempty"` // Outcome*: a change's progress, or failed for a problem
	Step     string `json:"step,omitempty"`    // where a failure happened, when known
	Duration string `json:"duration,omitempty"`
	Error    string `json:"error,omitempty"` // a failure's own words, without the service's name
	// Change is how logs before the fields above said a change; Upgrade
	// folds it into them, and nothing writes it now.
	Change *Change `json:"change,omitempty"`
	// Call is a coding agent's tool call (KindCall).
	Call *Call `json:"call,omitempty"`
}

// Lifecycle states of an instance, in Status.State and Event.State.
const (
	StateStarting = "starting"
	StateUp       = "up"
	StateStopping = "stopping"
	StateDown     = "down"
	StateWaiting  = "waiting"
	StateFailed   = "failed"
)

// New makes the controller for d.Project. It reads no state and touches no
// node until Up.
func New(d Deps) *Controller {
	id := d.Identity
	if id.Project == "" {
		id = instance.Identity{Project: d.Project.Name, File: d.Project.File, BaseFile: d.Project.File}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Controller{proj: d.Project, ident: id, id: id.ID(), base: d.Base,
		nodes: d.Nodes, remote: d.Remote, noRemote: d.NoRemote, reset: d.Reset, defaults: d.Defaults, roles: d.Roles, origin: map[string]origin{}, home: d.Home, former: d.Former, templateMaxAge: d.TemplateMaxAge, dbs: map[string]string{}, dbRefs: map[string]string{}, onEvent: d.OnEvent, log: d.Log.With("instance", id.ID()), detectSlots: d.DetectSlots,
		placement: map[string]string{}, busy: map[string]string{}, gates: map[string]*hold.Gate{}, routes: map[string]net.Listener{},
		forks: map[string]bool{}, pinned: map[string]bool{}, built: map[string]string{},
		hostPorts: map[string]int{}, running: map[string]bool{}, foreign: map[string]bool{},
		down: map[string]bool{}, teamSvcs: map[string]bool{}, owed: map[string]bool{}, away: map[string]Away{},
		applied: map[string]string{}, used: map[string]bool{}, ports: map[string][]int{}, overlays: map[*Controller]bool{}, shared: map[string]wire.SharedServer{}, own: map[string]bool{},
		leftoverWait: 30 * time.Second, leftovers: map[string][]string{}, needs: map[string]Need{}, routerPort: d.RouterPort, env: append([]EnvContributor{EnvContributorFunc(databaseEnvVars)}, d.Env...)}
}

// ID is the instance's runtime name.
func (c *Controller) ID() string { return c.id }

// Identity says which project and instance this is.
func (c *Controller) Identity() instance.Identity { return c.ident }

// IsOverlay reports whether this controller runs an overlay.
func (c *Controller) IsOverlay() bool { return c.base != nil }

// Project is the instance's loaded compose project.
func (c *Controller) Project() *compose.Project { return c.proj }

// dir is the project's per-user state directory.
func (c *Controller) dir() string { return defaults.StateDir(c.proj.Dir) }

// Remote is the node the "remote" placement means for this instance.
func (c *Controller) Remote() string { return c.remote }

// NoRemote is why Remote is "": no team machine, or several and none named.
func (c *Controller) NoRemote() string { return c.noRemote }

// event is a note: an event about nothing the fields can say.
func (c *Controller) event(format string, args ...any) {
	c.say(Event{}, format, args...)
}

// lifecycle is an event that moves the instance to state.
func (c *Controller) lifecycle(state, format string, args ...any) {
	e := Event{Kind: KindState, State: state}
	if state == StateFailed {
		e.Outcome = OutcomeFailed
	}
	c.say(e, format, args...)
}

// setPhase records where the instance is in its lifecycle (see phase).
func (c *Controller) setPhase(p string) {
	c.mu.Lock()
	c.phase = p
	c.mu.Unlock()
}

// emit logs e, keeps it among the last 100 events, and hands it to
// Deps.OnEvent.
func (c *Controller) emit(e Event) {
	c.log.Info(e.Message)
	c.mu.Lock()
	c.events = append(c.events, e)
	if len(c.events) > 100 {
		c.events = c.events[len(c.events)-100:]
	}
	c.mu.Unlock()
	if c.onEvent != nil {
		c.onEvent(e)
	}
}
