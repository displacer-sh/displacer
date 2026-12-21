package device

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
)

// ErrNoTeam is returned by anything that needs a team when this device
// isn't in one yet.
var ErrNoTeam = errors.New("this device isn't in a team: `displacer team create NAME --identity EMAIL` makes one, `displacer join` joins one")

// Options configure a Device. Dir, Identity and Name are required.
type Options struct {
	// Dir is the device's directory, <config>/team.
	Dir string
	// Identity is this daemon's TLS identity. Its fingerprint is what the
	// team's log binds this device to.
	Identity *tunnel.Identity
	// Name is this node's name, and the device's name in its team.
	Name string
	// Log receives operator logs. nil uses slog.Default.
	Log *slog.Logger
	// Now is the clock. nil uses time.Now.
	Now func() time.Time
	// Push calls a method on the connected node with the given TLS
	// fingerprint, through the daemon's mesh. The device uses it to send
	// machines records and envelopes. nil sends nothing.
	Push control.PushFunc
	// Remote reaches a control plane that runs elsewhere, over the mesh.
	// When it's nil, the device can only use a control plane inside the
	// daemon.
	Remote func(ctx context.Context, c ControlRef) (control.Caller, error)
	// DialMachine reaches a machine that waits to join at hub:NAME,
	// presenting its join code as the token and no credential. Machines at
	// host:port are reached directly, without it.
	DialMachine func(ctx context.Context, name, addr, code string) (*tunnel.Peer, error)
	// Build is this displacer's release (version.Version). It goes with
	// each certificate request, so a control plane can enforce the team's
	// minimum build.
	Build string
}

// Device is this laptop in its team: its key, its copy of the team's log,
// its certificate and, for a team of one, the control plane inside the
// daemon. Make one with [Open]. [Device.Start] runs its background work
// and [Device.Close] stops it. Its methods are safe for concurrent use.
type Device struct {
	o Options

	mu       sync.Mutex
	resealMu sync.Mutex // one re-seal at a time: resealMissing
	key      trust.Key
	log      *teamlog.Log // nil until in a team
	team     TeamFile
	ctl      *embedded // a team of one's control plane, else nil
	cert     trust.Cert
	certAt   time.Time
	offers   map[string]*offer // machines being added, by name
	joining  *joining          // a join waiting for approval
	// joined is the last join to end, approved or not, so a WaitJoin that
	// comes after it still hears how it went.
	joined   *joining
	teamGen  chan struct{} // closed and replaced when the team changes
	renewNow chan struct{}

	pendMu sync.Mutex // pending.json
	signMu sync.Mutex // one record signed and appended at a time
	joinMu sync.Mutex // a join finishing, or being cancelled

	moveHook func(step string) error // tests: fail Move at a step

	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup
}

// Open loads the device in o.Dir, making its key if it has none. A device
// that was in a team opens its log and, for a team of one, its control
// plane. One that was waiting for a join remembers it, and [Device.Start]
// goes on waiting.
func Open(ctx context.Context, o Options) (*Device, error) {
	if o.Identity == nil || o.Dir == "" || o.Name == "" {
		return nil, errors.New("device: a directory, a TLS identity and a name are required")
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	key, err := trust.LoadOrCreateKey(filepath.Join(o.Dir, deviceKeyFile))
	if err != nil {
		return nil, err
	}
	dctx, stop := context.WithCancel(context.WithoutCancel(ctx))
	d := &Device{o: o, key: key, offers: map[string]*offer{}, teamGen: make(chan struct{}),
		renewNow: make(chan struct{}, 1), ctx: dctx, stop: stop}
	ok, err := readJSON(d.path(teamFile), &d.team)
	if err != nil {
		stop()
		return nil, err
	}
	if !ok {
		var req JoinRequest
		if ok, err := readJSON(d.path(joinFile), &req); err != nil {
			stop()
			return nil, err
		} else if ok {
			d.joining = &joining{req: req, done: make(chan struct{})}
		}
		return d, nil
	}
	if err := d.load(ctx); err != nil {
		stop()
		return nil, err
	}
	return d, nil
}

// load opens the log and, for a team of one, its control plane.
func (d *Device) load(ctx context.Context) error {
	l, err := teamlog.Open(d.path(logFile))
	if err != nil {
		return err
	}
	if b := l.Blocked(); b != nil {
		d.o.Log.Error("the team's log stops at a record this build can't read", "err", b)
	}
	if l.Team() != d.team.Team {
		return fmt.Errorf("device: %s is for team %q, team.json says %q", logFile, l.Team(), d.team.Team)
	}
	d.log = l
	if d.team.Control.Embedded {
		e, err := openEmbedded(ctx, d.path(controlDir), d.o)
		if err != nil {
			return err
		}
		d.ctl = e
	}
	return nil
}

// Start runs the device's background work: renewing its certificate,
// pushing new records to the machines it is connected to, and waiting
// for a join that was pending when the device was opened. Certificates
// aren't kept across restarts, so it asks for one right away.
func (d *Device) Start() {
	d.renewSoon()
	d.wg.Go(d.renewLoop)
	d.wg.Go(d.pushLoop)
	d.wg.Go(d.resealLoop)
	d.mu.Lock()
	j := d.joining
	d.mu.Unlock()
	if j != nil {
		d.wg.Go(func() { d.runJoin(j) })
	}
}

// Close stops the background work, drops machine offers in progress and
// closes the embedded control plane. A pending join stays in join.json
// for the next Open.
func (d *Device) Close() {
	d.stop()
	d.mu.Lock()
	for name, of := range d.offers {
		_ = of.peer.Close()
		delete(d.offers, name)
	}
	d.mu.Unlock()
	d.wg.Wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctl != nil {
		d.ctl.close()
		d.ctl = nil
	}
}

// errClosed is work refused because the device is closing.
var errClosed = errors.New("device: closed")

// goTrackedLocked runs f on a goroutine that Close waits for, and reports
// whether it did: once Close has begun it runs nothing. d.mu is held.
// Close cancels d.ctx before it takes d.mu and waits, so every Add here
// happens before that Wait.
func (d *Device) goTrackedLocked(f func()) bool {
	if d.ctx.Err() != nil {
		return false
	}
	d.wg.Go(f)
	return true
}

func (d *Device) path(name string) string { return filepath.Join(d.o.Dir, name) }

// TLS returns the fingerprint of this daemon's TLS certificate.
func (d *Device) TLS() string { return d.o.Identity.Fingerprint }

// KeyID returns the ID of this device's trust key.
func (d *Device) KeyID() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.key.ID()
}

// InTeam reports whether this device is in a team. A device waiting for a
// join to be approved isn't in one yet.
func (d *Device) InTeam() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.log != nil
}

// Team returns team.json's contents, and false when not in a team.
func (d *Device) Team() (TeamFile, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.team, d.log != nil
}

// State returns a copy of the team's state as this device's log has it,
// or [ErrNoTeam]. Changing the copy changes nothing.
func (d *Device) State() (*trust.State, error) {
	l, err := d.teamLog()
	if err != nil {
		return nil, err
	}
	return l.State(), nil
}

// teamLog returns the team's log, or ErrNoTeam.
func (d *Device) teamLog() (*teamlog.Log, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.log == nil {
		return nil, ErrNoTeam
	}
	return d.log, nil
}

// changed is closed the next time the team is created, joined or left.
func (d *Device) changed() <-chan struct{} {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.teamGen
}

// setTeam makes t this device's team, with its log and control plane. It
// forgets the certificate, which was for the team before.
func (d *Device) setTeam(t TeamFile, l *teamlog.Log, e *embedded) error {
	if err := writeJSON(d.path(teamFile), t); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.team, d.log, d.ctl = t, l, e
	d.cert, d.certAt = trust.Cert{}, time.Time{}
	close(d.teamGen)
	d.teamGen = make(chan struct{})
	return nil
}

// caller reaches the team's control plane, or returns ErrNoTeam.
func (d *Device) caller(ctx context.Context) (control.Client, error) {
	d.mu.Lock()
	e, ref, in := d.ctl, d.team.Control, d.log != nil
	d.mu.Unlock()
	if !in {
		return control.Client{}, ErrNoTeam
	}
	return d.callerFor(ctx, ref, e)
}

// callerFor reaches the control plane at ref: e in process when it's not
// nil, else over the mesh through Options.Remote.
func (d *Device) callerFor(ctx context.Context, ref ControlRef, e *embedded) (control.Client, error) {
	if e != nil {
		return e.caller(d.TLS(), d.o.Name), nil
	}
	if d.o.Remote == nil {
		return control.Client{}, errors.New("device: no way to reach a control plane")
	}
	c, err := d.o.Remote(ctx, ref)
	if err != nil {
		return control.Client{}, fmt.Errorf("control plane %s: %w", ref, err)
	}
	return control.Client{C: c}, nil
}
