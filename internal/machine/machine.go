package machine

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"displacer.sh/displacer/internal/control"
	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/provision"
	"displacer.sh/displacer/internal/teamlog"
	"displacer.sh/displacer/internal/trust"
)

// Options configure a [Machine].
type Options struct {
	// Dir is where its files are: <agent state>/team.
	Dir string
	// Name is this node's name, offered to an enrolling device.
	Name string
	// TLS is the fingerprint of this node's TLS certificate.
	TLS string
	// Now is the clock for certificates and credential expiry; time.Now
	// if nil.
	Now func() time.Time
	// Log is where the machine logs; slog.Default if nil.
	Log *slog.Logger
	// Build is this displacer's release (version.Version). Below the
	// team's minimum build the machine refuses team sessions.
	Build string
	// Provision is the join credential `displacer machine new` made for
	// this machine, if any. Its code is the join code, it stops working
	// when it expires, and the log the machine takes must chain to its
	// root key. An expired one falls back to a fresh code.
	Provision *provision.Credential
	// Joined, if set, is called once the machine takes a team's log from
	// a device that proved the join code.
	Joined func()
}

// Machine is one server's team membership. Make one with [Open] and stop
// it with [Machine.Close]. Its methods are safe for concurrent use: the
// mesh calls its checks from many sessions at once.
type Machine struct {
	o   Options
	key trust.Key
	log *teamlog.Log

	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu        sync.Mutex
	tf        teamFile
	code      string                // the join code, "" once used or when joining otherwise
	prov      *provision.Credential // the credential code came from, if it did
	syncCerts map[string]trust.Cert // certificates of KindSync sessions, by TLS fingerprint
	ctl       func(ctx context.Context) (control.Caller, error)
	removed   bool // warned that this machine was removed

	polMu   sync.Mutex
	polSeen bool
	polDoc  string
	pol     policy.Policy
	polErr  error
}

// Open loads the machine's key, log and team file from o.Dir, making the
// key on first use. A machine in no team, with no enrollment pending,
// gets a fresh join code, or the code of o.Provision while that hasn't
// expired. If the log names a team but team.json doesn't (a crash between
// writing the two), team.json is completed from the log and counts every
// record as acted on. A team.json naming another team than the log is an
// error.
func Open(o Options) (*Machine, error) {
	if o.Dir == "" || o.Name == "" || !trust.ValidTLS(o.TLS) {
		return nil, errors.New("machine: a directory, a name and a TLS fingerprint are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	key, err := trust.LoadOrCreateKey(filepath.Join(o.Dir, "machine.key"))
	if err != nil {
		return nil, err
	}
	lg, err := teamlog.Open(filepath.Join(o.Dir, "log.jsonl"))
	if err != nil {
		return nil, err
	}
	if b := lg.Blocked(); b != nil {
		o.Log.Error("the team's log stops at a record this build can't read", "err", b)
	}
	tf, err := loadTeamFile(o.Dir)
	if err != nil {
		return nil, err
	}
	team := lg.Team()
	switch {
	case team != "" && tf.Team == "":
		tf.Team = team
		tf.Acted, _ = lg.Head()
		tf.Pending = nil
		if err := saveTeamFile(o.Dir, tf); err != nil {
			return nil, err
		}
	case team != tf.Team:
		return nil, fmt.Errorf("machine: %s names team %q but its log is of team %q", teamFileName, tf.Team, team)
	}
	ctx, stop := context.WithCancel(context.Background())
	m := &Machine{o: o, key: key, log: lg, tf: tf, ctx: ctx, stop: stop, syncCerts: map[string]trust.Cert{}}
	if tf.Team == "" && tf.Pending == nil {
		m.code = newCode()
		switch p := o.Provision; {
		case p == nil:
		case p.Expired(o.Now()):
			o.Log.Error("this machine's join credential expired, so it prints a join code instead: "+
				"make a new credential with `displacer machine new`, or add it with `displacer machine add`", "expired", p.Expires)
		default:
			m.code, m.prov = p.Code, p
		}
	}
	return m, nil
}

// Provisioned reports whether the machine waits to join with a credential
// from `displacer machine new`, and until when it works.
func (m *Machine) Provisioned() (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.prov == nil || m.code == "" {
		return time.Time{}, false
	}
	return m.prov.Expires, true
}

// Close makes [Machine.Run] return and stops the goroutines the Machine
// started itself (the delayed closes of caught-up sync sessions), waiting
// for those. Run's caller still waits for Run.
func (m *Machine) Close() {
	m.stop()
	m.wg.Wait()
}

// newCode is a one-time join code: 128 random bits, URL-safe base64. It
// never starts with "-", which a shell command line would take for a flag
// (`displacer machine add NAME ADDR CODE`). Its error is ignored because
// crypto/rand.Read never returns one.
func newCode() string {
	b := make([]byte, 16)
	for {
		_, _ = rand.Read(b)
		if c := base64.RawURLEncoding.EncodeToString(b); c[0] != '-' {
			return c
		}
	}
}

// Key is the machine's public trust key.
func (m *Machine) Key() trust.PublicKey { return m.key.Public() }

// Words are the six words of the machine's trust key.
func (m *Machine) Words() []string { return trust.Words(m.key.Public()) }

// JoinCode is the one-time join code while the machine waits to be added
// to a team by a device, or "" otherwise. The agent uses it as its mesh
// token, so a session that proves it is [mesh.KindEnroll].
func (m *Machine) JoinCode() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.code
}

// Team is the ID of the machine's team, or "" if it's in none.
func (m *Machine) Team() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tf.Team
}

// TeamName is the team's name from the log, or "" if it's in none.
func (m *Machine) TeamName() string {
	var name string
	m.log.View(func(st *trust.State) { name = st.TeamName() })
	return name
}

// FoundingName is the name the team record gave the team, which a rename
// leaves: what the machine names after its team keeps its name.
func (m *Machine) FoundingName() string {
	var name string
	m.log.View(func(st *trust.State) { name = st.FoundingName() })
	return name
}

// Control is the control plane the machine enrolled through, and false
// if it joined through a device instead.
func (m *Machine) Control() (ControlInfo, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tf.Control == nil {
		return ControlInfo{}, false
	}
	return *m.tf.Control, true
}

// Log is the machine's copy of the team log. Records added to it take
// effect at once for [Machine.TeamAuth] and [Machine.Authorize], and
// [Machine.Run] acts on them.
func (m *Machine) Log() *teamlog.Log { return m.log }

// self is this machine in st: the machine whose TLS fingerprint and key
// are this one's. It is gone once the machine is removed.
func (m *Machine) self(st *trust.State) (trust.Machine, bool) {
	me, ok := st.MachineByTLS(m.o.TLS)
	if !ok || !me.Key.Equal(m.key.Public()) {
		return trust.Machine{}, false
	}
	return me, true
}
