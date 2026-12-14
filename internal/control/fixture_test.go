package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"displacer.sh/displacer/internal/controlstore"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// fixture is a control plane serving one team: an owner (who holds the
// root and admin keys), a member, each with a device, and a machine.
type fixture struct {
	t     *testing.T
	ctx   context.Context
	path  string
	store *controlstore.Store
	srv   *Server
	key   trust.Key // the control plane's
	now   time.Time
	team  string
	st    *trust.State // the team's log as the fixture signed it

	root, admin, ownerDev, memDev, mach trust.Key
	owner, member, ownerDevID, memDevID string

	pushMu sync.Mutex
	pushed map[string]int // tls fingerprint -> records pushed
}

// Callers, known by their TLS fingerprints.
var (
	fpOwner   = fp("owner-dev")
	fpMember  = fp("member-dev")
	fpMachine = fp("devbox")
	fpNobody  = fp("nobody")
)

func fp(label string) string {
	s := sha256.Sum256([]byte(label))
	return hex.EncodeToString(s[:])
}

func mustKey(t *testing.T) trust.Key {
	t.Helper()
	k, err := trust.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func mustID(t *testing.T) string {
	t.Helper()
	id, err := trust.NewID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// newServer opens a control plane on a fresh database.
func newServer(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, ctx: t.Context(), path: filepath.Join(t.TempDir(), "control.db"),
		key: mustKey(t), now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC), pushed: map[string]int{}}
	f.open()
	return f
}

// open (re)opens the store and a Server on it.
func (f *fixture) open() {
	f.t.Helper()
	store, err := controlstore.Open(f.ctx, f.path)
	if err != nil {
		f.t.Fatal(err)
	}
	srv, err := New(f.ctx, Options{Store: store, Key: f.key, Name: "control", Now: func() time.Time { return f.now },
		Log: slog.New(slog.DiscardHandler), Push: f.push})
	if err != nil {
		f.t.Fatal(err)
	}
	f.store, f.srv = store, srv
	f.t.Cleanup(func() { srv.Close(); _ = store.Close() })
}

func (f *fixture) push(_ context.Context, tlsFP, method string, params any) error {
	if method != wire.MCtlRecords {
		f.t.Errorf("pushed %s", method)
	}
	f.pushMu.Lock()
	defer f.pushMu.Unlock()
	f.pushed[tlsFP] += len(params.(wire.CtlRecords).Records)
	return nil
}

// as is a Client for the caller with fingerprint tlsFP.
func (f *fixture) as(tlsFP string) Client { return Client{C: f.srv.Local(tlsFP, "node")} }

// sign signs the next record of the fixture's log.
func (f *fixture) sign(k trust.Key, kind string, body any) trust.Record {
	f.t.Helper()
	_, head := f.st.Head()
	f.now = f.now.Add(time.Second)
	r, err := trust.Sign(k, f.team, f.st.Next(), head, kind, body, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

// try appends a signed record as caller and, if the control plane takes
// it, applies it to the fixture's log too.
func (f *fixture) try(caller string, r trust.Record) error {
	f.t.Helper()
	if _, err := f.as(caller).Append(f.ctx, r); err != nil {
		return err
	}
	if err := f.st.Apply(r); err != nil {
		f.t.Fatalf("control plane took a record trust refuses: %v", err)
	}
	return nil
}

// add signs and appends a record that must be taken.
func (f *fixture) add(caller string, k trust.Key, kind string, body any) trust.Record {
	f.t.Helper()
	r := f.sign(k, kind, body)
	if err := f.try(caller, r); err != nil {
		f.t.Fatalf("append %s: %v", kind, err)
	}
	return r
}

// newTeam serves a team: the owner creates it and enrolls their device
// (as nobody, since there is no device yet), then adds the rest.
func newTeam(t *testing.T) *fixture {
	t.Helper()
	f := newServer(t)
	f.team, f.st = mustID(t), trust.NewState()
	f.root, f.admin, f.ownerDev, f.memDev, f.mach = mustKey(t), mustKey(t), mustKey(t), mustKey(t), mustKey(t)
	f.owner, f.member, f.ownerDevID, f.memDevID = mustID(t), mustID(t), mustID(t), mustID(t)

	f.add(fpOwner, f.root, trust.KindTeam, trust.TeamBody{Name: "Acme", Root: f.root.Public()})
	f.add(fpOwner, f.root, trust.KindAdminAdd, trust.AdminBody{Person: f.owner, Key: f.admin.Public()})
	f.add(fpOwner, f.admin, trust.KindControlKey, trust.ControlKeyBody{Key: f.key.Public()})
	f.add(fpOwner, f.root, trust.KindPersonAdd, trust.PersonAddBody{ID: f.owner, Name: "Olive", Identity: "olive@acme.dev", Role: trust.RoleOwner})
	f.add(fpOwner, f.admin, trust.KindDeviceAdd, trust.DeviceAddBody{ID: f.ownerDevID, Person: f.owner, Key: f.ownerDev.Public(), TLS: fpOwner, Name: "olive-mbp"})
	f.add(fpOwner, f.admin, trust.KindPersonAdd, trust.PersonAddBody{ID: f.member, Name: "Mel", Identity: "mel@acme.dev", Role: trust.RoleMember})
	f.add(fpOwner, f.admin, trust.KindDeviceAdd, trust.DeviceAddBody{ID: f.memDevID, Person: f.member, Key: f.memDev.Public(), TLS: fpMember, Name: "mel-mbp"})
	f.add(fpOwner, f.admin, trust.KindMachineAdd, trust.MachineAddBody{Name: "devbox", Key: f.mach.Public(), TLS: fpMachine, Tags: []string{"env:dev"}})
	return f
}

// head is the fixture's head seq.
func (f *fixture) head() uint64 { seq, _ := f.st.Head(); return seq }

func (f *fixture) waitPushes() { f.srv.wg.Wait() }

// audited returns the team's audit actions with their actors.
func (f *fixture) audited() []controlstore.Entry {
	f.t.Helper()
	es, err := f.store.AuditSince(f.ctx, f.team, time.Time{}, 0)
	if err != nil {
		f.t.Fatal(err)
	}
	return es
}
