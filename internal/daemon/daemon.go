package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"displacer.sh/displacer/internal/config"
	"displacer.sh/displacer/internal/controller"
	"displacer.sh/displacer/internal/device"
	"displacer.sh/displacer/internal/dockerapi"
	"displacer.sh/displacer/internal/dockerengine"
	"displacer.sh/displacer/internal/eventlog"
	"displacer.sh/displacer/internal/instance"
	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/pairing"
	"displacer.sh/displacer/internal/registry"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/version"
)

// Daemon is the per-user process on the developer's machine. Make one with
// New, add a build's routes with Extend, then call Run.
type Daemon struct {
	cfg      config.Config
	pairs    pairing.Store
	log      *slog.Logger
	nodeName string
	former   []string  // names this machine ran as before (nodename.go); set before any project starts
	envFile  string    // the env file Settings writes (SetEnvFile)
	started  time.Time // when New made it
	rt       *node.Runtime
	identity *tunnel.Identity
	mesh     *mesh.Mesh      // set by Run
	dev      *device.Device  // this laptop in its team; set by Run
	hubRel   hubRelease      // the joined hub's release, as the stats round read it (hubupdate.go)
	reach    reachBook       // where machines said they listen (readdress.go)
	ctx      context.Context // lives as long as the daemon
	stop     context.CancelFunc
	wg       sync.WaitGroup // goroutines Run waits for
	links    linkWatch
	stats    *statsBook // machine stats and traffic
	warm     warmer     // images pulled ahead of time
	coding   codingBook // coding agents on the MCP server
	newbies  newcomers  // machines that `machine new` made credentials for

	mu       sync.Mutex
	projects map[string]*project // by project name
	subs     map[chan controller.Event]string

	// worktree discovery
	suppressed map[string]bool // overlay compose files not to start on their own
	// unloadable are registrations whose compose file is there but doesn't
	// load now; kept in projects.json so they come back once it does.
	unloadable map[string]registration
	pending    map[string]bool    // overlay compose files being started by discovery
	events     []controller.Event // daemon-wide, for clients that attach late
	evlog      *eventlog.Log      // events on disk; nil when it couldn't be opened

	exts     []Extension  // routes a build adds to the socket API (Extend)
	attached []attachment // servers that live as long as the daemon (see Attach)
	snap     *Snapshot    // every instance's status, kept for clients
	updates  *appUpdates  // what the release channel offers the app; nil without a channel
	// detecting bounds how many worktrees run change detection (git) at
	// once (controller.Deps.DetectSlots).
	detecting chan struct{}
	finder    instance.Finder // the bases' worktrees, for discovery
}

// detectAtOnce is how many worktrees may run change detection at once.
const detectAtOnce = 2

// New prepares a daemon for this machine's node. nodeName is the name the
// agents know this machine by. It needs the local Docker engine to answer,
// and pulls with the user's own Docker logins, as `docker pull` does.
func New(cfg config.Config, pairs pairing.Store, nodeName string, log *slog.Logger) (*Daemon, error) {
	d, err := dockerapi.New(cfg.Docker.Host)
	if err != nil {
		return nil, err
	}
	if err := d.Ping(context.Background()); err != nil {
		return nil, fmt.Errorf("local Docker: %w", err)
	}
	id, err := tunnel.LoadOrCreateIdentity(IdentityDir(cfg.Dir))
	if err != nil {
		return nil, err
	}
	dm := &Daemon{started: time.Now(), cfg: cfg, pairs: pairs, log: log, nodeName: nodeName, identity: id,
		projects: map[string]*project{}, subs: map[chan controller.Event]string{},
		suppressed: map[string]bool{}, unloadable: map[string]registration{}, pending: map[string]bool{}, links: linkWatch{up: map[string]bool{}},
		stats: newStatsBook(cfg.Daemon.StatsEvery), warm: newWarmer(), updates: newAppUpdates(cfg.Update, version.Version),
		detecting: make(chan struct{}, detectAtOnce)}
	dm.snap = NewSnapshot(dm, 0)
	dm.rt = node.New(dockerengine.New(d, cfg.Runtime.ProxyImage), nodeName, dm.dialPeer, node.Options{
		ReadyTimeout: cfg.Runtime.ReadyTimeout, ProxyImage: cfg.Runtime.ProxyImage, Log: log,
		Registry: registry.DockerConfig{}.Login,
		Session:  func(ctx context.Context, name string) (*tunnel.Peer, error) { return dm.mesh.Session(ctx, name) }})
	return dm, nil
}

// Run serves until ctx is done. Projects registered before a restart are
// brought back up. On exit every project stays registered and its
// containers keep running where they are: the next start adopts the
// unchanged ones, and `displacer down` is what stops a project.
func (d *Daemon) Run(ctx context.Context) error {
	ctx, d.stop = context.WithCancel(ctx)
	defer d.stop()
	d.ctx = ctx
	if err := os.MkdirAll(d.cfg.Dir, 0o700); err != nil {
		return err
	}
	d.openEvents()
	defer d.closeEvents() // after every other deferred step, which may still publish
	if err := d.openDevice(ctx); err != nil {
		return err
	}
	d.mesh = mesh.New(ctx, mesh.Config{Name: d.nodeName, Identity: d.identity, Role: mesh.RoleLaptop,
		Handler: d.rt.Handler(), OnChange: d.onLinkChange, RPCs: d.dev.RPCs(), Log: d.log})
	defer d.wg.Wait()
	defer d.mesh.Close()
	defer d.dev.Close() // before the mesh: its work may be waiting on links
	d.ensureTeam(ctx)
	d.dev.Start()
	d.linkAll()
	d.goTracked(func() { d.relinkLoop(ctx) })
	d.takeOverRename(ctx)
	srv, err := d.serve()
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(d.cfg.SocketPath()) }()
	defer func() { _ = srv.Close() }()
	d.note("daemon started: node %s, control socket %s", d.nodeName, d.cfg.SocketPath())
	d.serveRouter(ctx)
	d.startAttached(ctx)

	d.goTracked(func() { d.statsLoop(ctx) })
	d.goTracked(func() { d.snap.Run(ctx) })
	d.goTracked(func() { d.autoMoveLoop(ctx) })
	d.goTracked(func() { d.warmLoop(ctx) })
	d.goTracked(func() { d.pendingLoop(ctx) })
	d.goTracked(func() {
		d.restore(ctx)
		d.discoverLoop(ctx)
	})

	<-ctx.Done()
	d.note("daemon stopping")
	return nil
}

// relinkLoop picks up new pairings, machines and a joined hub every few
// seconds, and renews this device's certificate when machines refuse it,
// until ctx ends.
func (d *Daemon) relinkLoop(ctx context.Context) {
	var refused time.Time
	for {
		select {
		case <-time.After(5 * time.Second):
			d.linkAll()
			d.certRefused(&refused)
		case <-ctx.Done():
			return
		}
	}
}

// IdentityDir is where this machine's certificate lives.
func IdentityDir(configDir string) string { return filepath.Join(configDir, "identity") }

// goTracked runs f in a goroutine that Run waits for before it returns.
func (d *Daemon) goTracked(f func()) { d.wg.Go(f) }

// dialPeer is the local runtime's route to a service on another node. A
// laptop's projects are its own, so it names no owner.
func (d *Daemon) dialPeer(ctx context.Context, peer, _, project, service string, port int) (net.Conn, error) {
	return d.mesh.Dial(ctx, peer, "", project, service, port)
}
