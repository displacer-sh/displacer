package trust

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"testing"
	"time"
)

// fixture is a team built record by record, with the keys that signed it.
type fixture struct {
	t    *testing.T
	s    *State
	recs []Record
	now  time.Time

	root, admin, ctl Key
	ownerDev, memDev Key
	mach             Key
	owner, member    string // person IDs
	ownerDevID       string
	memDevID         string
}

func mustKey(t *testing.T) Key {
	t.Helper()
	k, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func mustID(t *testing.T) string {
	t.Helper()
	id, err := NewID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// fp makes a distinct TLS fingerprint from a label.
func fp(label string) string {
	s := sha256.Sum256([]byte(label))
	return hex.EncodeToString(s[:])
}

// sign signs the next record for the fixture's state.
func (f *fixture) sign(k Key, kind string, body any) Record {
	f.t.Helper()
	_, head := f.s.Head()
	f.now = f.now.Add(time.Second)
	r, err := Sign(k, "team-1", f.s.Next(), head, kind, body, f.now)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

// apply signs and applies a record that must be accepted.
func (f *fixture) apply(k Key, kind string, body any) Record {
	f.t.Helper()
	r := f.sign(k, kind, body)
	if err := f.s.Apply(r); err != nil {
		f.t.Fatalf("apply %s: %v", kind, err)
	}
	f.recs = append(f.recs, r)
	return r
}

// try signs and applies a record, returning Apply's error.
func (f *fixture) try(k Key, kind string, body any) error {
	f.t.Helper()
	return f.s.Apply(f.sign(k, kind, body))
}

// newFixture builds a full team: team, admin.add, control.key, the owner
// and a member, a device each, a machine, a policy and an env.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		t: t, s: NewState(), now: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		root: mustKey(t), admin: mustKey(t), ctl: mustKey(t),
		ownerDev: mustKey(t), memDev: mustKey(t), mach: mustKey(t),
		owner: mustID(t), member: mustID(t), ownerDevID: mustID(t), memDevID: mustID(t),
	}
	f.apply(f.root, KindTeam, TeamBody{Name: "Acme", Root: f.root.Public()})
	f.apply(f.root, KindAdminAdd, AdminBody{Person: f.owner, Key: f.admin.Public()})
	f.apply(f.admin, KindControlKey, ControlKeyBody{Key: f.ctl.Public()})
	f.apply(f.root, KindPersonAdd, PersonAddBody{ID: f.owner, Name: "Olive", Identity: "olive@acme.dev", Role: RoleOwner})
	f.apply(f.admin, KindPersonAdd, PersonAddBody{ID: f.member, Name: "Mel", Identity: "github:mel", Role: RoleMember})
	f.apply(f.admin, KindDeviceAdd, DeviceAddBody{ID: f.ownerDevID, Person: f.owner, Key: f.ownerDev.Public(), TLS: fp("owner-dev"), Name: "olive-mbp"})
	f.apply(f.admin, KindDeviceAdd, DeviceAddBody{ID: f.memDevID, Person: f.member, Key: f.memDev.Public(), TLS: fp("mem-dev"), Name: "mel-mbp"})
	f.apply(f.admin, KindMachineAdd, MachineAddBody{Name: "devbox", Key: f.mach.Public(), TLS: fp("devbox"), Tags: []string{"env:dev"}})
	f.apply(f.admin, KindPolicy, PolicyBody{Document: "grants: []\n"})
	f.apply(f.admin, KindEnvSet, f.envBody(1))
	return f
}

func (f *fixture) envBody(version uint64) EnvSetBody {
	rec := []string{f.admin.ID(), f.mach.ID(), f.memDev.ID()}
	slices.Sort(rec)
	return EnvSetBody{Name: "dev", MachineTags: []string{"env:dev"}, Laptops: true, Recipients: rec, Version: version, SHA256: fp("env-v1")}
}
