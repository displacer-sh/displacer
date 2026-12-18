package trust

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestApply_BadRecords_RefusedHeadUnchanged(t *testing.T) {
	t.Parallel()
	type tc struct {
		name  string
		setup func(f *fixture)
		rec   func(f *fixture) Record
		want  error
	}
	policy := PolicyBody{Document: "x"}
	cases := []tc{
		{"bad signature", nil, func(f *fixture) Record {
			r := f.sign(f.admin, KindPolicy, policy)
			r.Sig[0] ^= 1
			return r
		}, ErrSignature},
		{"body changed after signing", nil, func(f *fixture) Record {
			r := f.sign(f.admin, KindPolicy, policy)
			r.Body = json.RawMessage(`{"document":"y"}`)
			return r
		}, ErrSignature},
		{"broken prev", nil, func(f *fixture) Record {
			r, _ := Sign(f.admin, "team-1", f.s.Next(), fp("other"), KindPolicy, policy, f.now)
			return r
		}, ErrChain},
		{"replayed seq", nil, func(f *fixture) Record { return f.recs[len(f.recs)-1] }, ErrChain},
		{"old seq re-signed", nil, func(f *fixture) Record {
			seq, _ := f.s.Head()
			r, _ := Sign(f.admin, "team-1", seq-1, f.recs[seq-3].Hash(), KindPolicy, policy, f.now)
			return r
		}, ErrChain},
		{"skipped seq", nil, func(f *fixture) Record {
			_, head := f.s.Head()
			r, _ := Sign(f.admin, "team-1", f.s.Next()+1, head, KindPolicy, policy, f.now)
			return r
		}, ErrChain},
		{"seq 0", nil, func(f *fixture) Record {
			r, _ := Sign(f.admin, "team-1", 0, "", KindPolicy, policy, f.now)
			return r
		}, ErrChain},
		{"wrong team", nil, func(f *fixture) Record {
			_, head := f.s.Head()
			r, _ := Sign(f.admin, "team-2", f.s.Next(), head, KindPolicy, policy, f.now)
			return r
		}, ErrChain},
		{"second team record", nil, func(f *fixture) Record {
			return f.sign(f.root, KindTeam, TeamBody{Name: "Again", Root: f.root.Public()})
		}, ErrChain},
		{"unknown signer", nil, func(f *fixture) Record { return f.sign(mustKey(f.t), KindPolicy, policy) }, ErrNotAllowed},
		{"control key signing a record", nil, func(f *fixture) Record { return f.sign(f.ctl, KindPolicy, policy) }, ErrNotAllowed},
		{"admin signing admin.add", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindAdminAdd, AdminBody{Person: f.member, Key: mustKey(f.t).Public()})
		}, ErrNotAllowed},
		{"admin signing admin.remove", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindAdminRemove, AdminBody{Person: f.owner, Key: f.admin.Public()})
		}, ErrNotAllowed},
		{"removed admin signing", func(f *fixture) {
			f.apply(f.root, KindAdminRemove, AdminBody{Person: f.owner, Key: f.admin.Public()})
		}, func(f *fixture) Record { return f.sign(f.admin, KindPolicy, policy) }, ErrNotAllowed},
		{"revoked device signing device.add", func(f *fixture) {
			f.apply(f.admin, KindDeviceRevoke, DeviceRevokeBody{ID: f.memDevID})
		}, func(f *fixture) Record {
			return f.sign(f.memDev, KindDeviceAdd, DeviceAddBody{ID: mustID(f.t), Person: f.member, Key: mustKey(f.t).Public(), TLS: fp("new"), Name: "x"})
		}, ErrNotAllowed},
		{"device adding a device for another person", nil, func(f *fixture) Record {
			return f.sign(f.memDev, KindDeviceAdd, DeviceAddBody{ID: mustID(f.t), Person: f.owner, Key: mustKey(f.t).Public(), TLS: fp("new"), Name: "x"})
		}, ErrNotAllowed},
		{"device revoking another person's device", nil, func(f *fixture) Record {
			return f.sign(f.memDev, KindDeviceRevoke, DeviceRevokeBody{ID: f.ownerDevID})
		}, ErrNotAllowed},
		{"admin removing the owner", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPersonRemove, PersonRemoveBody{ID: f.owner})
		}, ErrNotAllowed},
		{"admin demoting the owner", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPersonRole, PersonRoleBody{ID: f.owner, Role: RoleAdmin})
		}, ErrNotAllowed},
		{"admin making an owner", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPersonRole, PersonRoleBody{ID: f.member, Role: RoleOwner})
		}, ErrNotAllowed},
		{"admin adding an owner", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPersonAdd, PersonAddBody{ID: mustID(f.t), Name: "O2", Identity: "o2@acme.dev", Role: RoleOwner})
		}, ErrNotAllowed},
		{"duplicate TLS: device takes a machine's", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindDeviceAdd, DeviceAddBody{ID: mustID(f.t), Person: f.member, Key: mustKey(f.t).Public(), TLS: fp("devbox"), Name: "x"})
		}, ErrInvalid},
		{"duplicate TLS: machine takes a device's", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindMachineAdd, MachineAddBody{Name: "m2", Key: mustKey(f.t).Public(), TLS: fp("owner-dev")})
		}, ErrInvalid},
		{"duplicate TLS: a revoked device's", func(f *fixture) {
			f.apply(f.admin, KindDeviceRevoke, DeviceRevokeBody{ID: f.memDevID})
		}, func(f *fixture) Record {
			return f.sign(f.admin, KindDeviceAdd, DeviceAddBody{ID: mustID(f.t), Person: f.member, Key: mustKey(f.t).Public(), TLS: fp("mem-dev"), Name: "x"})
		}, ErrInvalid},
		{"duplicate device ID", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindDeviceAdd, DeviceAddBody{ID: f.memDevID, Person: f.member, Key: mustKey(f.t).Public(), TLS: fp("new"), Name: "x"})
		}, ErrInvalid},
		{"device key reused", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindDeviceAdd, DeviceAddBody{ID: mustID(f.t), Person: f.member, Key: f.mach.Public(), TLS: fp("new"), Name: "x"})
		}, ErrInvalid},
		{"duplicate machine name", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindMachineAdd, MachineAddBody{Name: "devbox", Key: mustKey(f.t).Public(), TLS: fp("new")})
		}, ErrInvalid},
		{"control key that is an admin key", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindControlKey, ControlKeyBody{Key: f.admin.Public()})
		}, ErrInvalid},
		{"revoking an unknown device", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindDeviceRevoke, DeviceRevokeBody{ID: mustID(f.t)})
		}, ErrInvalid},
		{"removing an unknown machine", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindMachineRemove, MachineRemoveBody{Name: "nope"})
		}, ErrInvalid},
		{"removing an unknown person", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPersonRemove, PersonRemoveBody{ID: mustID(f.t)})
		}, ErrInvalid},
		{"device for an unknown person", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindDeviceAdd, DeviceAddBody{ID: mustID(f.t), Person: mustID(f.t), Key: mustKey(f.t).Public(), TLS: fp("new"), Name: "x"})
		}, ErrInvalid},
		{"env version not newer", nil, func(f *fixture) Record { return f.sign(f.admin, KindEnvSet, f.envBody(1)) }, ErrInvalid},
		{"env recipient is the control key", nil, func(f *fixture) Record {
			b := f.envBody(2)
			b.Recipients = []string{f.ctl.ID()}
			return f.sign(f.admin, KindEnvSet, b)
		}, ErrInvalid},
		{"env recipients unsorted", nil, func(f *fixture) Record {
			b := f.envBody(2)
			b.Recipients[0], b.Recipients[1] = b.Recipients[1], b.Recipients[0]
			return f.sign(f.admin, KindEnvSet, b)
		}, ErrInvalid},
		{"bad tag", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindMachineTags, MachineTagsBody{Name: "devbox", Tags: []string{"Env Dev"}})
		}, ErrInvalid},
		{"bad role", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPersonRole, PersonRoleBody{ID: f.member, Role: "god"})
		}, ErrInvalid},
		{"empty person name", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPersonAdd, PersonAddBody{ID: mustID(f.t), Identity: "a@b.dev", Role: RoleMember})
		}, ErrInvalid},
		{"duplicate identity", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPersonAdd, PersonAddBody{ID: mustID(f.t), Name: "M", Identity: "github:mel", Role: RoleMember})
		}, ErrInvalid},
		{"unknown body field needs an update", nil, func(f *fixture) Record {
			return f.sign(f.admin, KindPolicy, map[string]string{"document": "x", "extra": "y"})
		}, ErrUpdate},
		{"non-canonical body", nil, func(f *fixture) Record {
			r := f.sign(f.admin, KindPolicy, policy)
			r.Body = json.RawMessage(`{ "document": "x" }`)
			r.Sig = f.admin.Sign(r.signingBytes())
			return r
		}, ErrInvalid},
		{"unknown kind needs an update", nil, func(f *fixture) Record { return f.sign(f.admin, "person.promote", policy) }, ErrUpdate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			if c.setup != nil {
				c.setup(f)
			}
			r := c.rec(f)
			seq, hash := f.s.Head()
			err := f.s.Apply(r)
			if !errors.Is(err, c.want) {
				t.Fatalf("Apply = %v, want %v", err, c.want)
			}
			if s2, h2 := f.s.Head(); s2 != seq || h2 != hash {
				t.Fatal("a refused record moved the head")
			}
		})
	}
}

func TestApply_MemberSigningAdminKinds_Refused(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	bodies := map[string]any{
		KindControlKey:    ControlKeyBody{Key: mustKey(t).Public()},
		KindControlRemove: ControlRemoveBody{Key: f.ctl.ID()},
		KindPersonAdd:     PersonAddBody{ID: mustID(t), Name: "N", Identity: "n@acme.dev", Role: RoleMember},
		KindPersonRole:    PersonRoleBody{ID: f.member, Role: RoleAdmin},
		KindPersonRemove:  PersonRemoveBody{ID: f.member},
		KindMachineAdd:    MachineAddBody{Name: "m2", Key: mustKey(t).Public(), TLS: fp("m2")},
		KindMachineTags:   MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}},
		KindMachineRemove: MachineRemoveBody{Name: "devbox"},
		KindPolicy:        PolicyBody{Document: "x"},
		KindEnvSet:        f.envBody(2),
		KindEnvRemove:     EnvRemoveBody{Name: "dev"},
		KindAdminAdd:      AdminBody{Person: f.member, Key: f.memDev.Public()},
		KindAdminRemove:   AdminBody{Person: f.owner, Key: f.admin.Public()},
		KindRepoSet:       RepoSetBody{Repo: "acme/api", Branch: "main"},
		KindRepoRemove:    RepoRemoveBody{Repo: "acme/api"},
	}
	for kind, body := range bodies {
		t.Run(kind, func(t *testing.T) {
			if err := f.try(f.memDev, kind, body); !errors.Is(err, ErrNotAllowed) {
				t.Fatalf("member signing %s = %v, want ErrNotAllowed", kind, err)
			}
		})
	}
}

func TestApply_RootChangesOwner_Accepted(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.root, KindPersonRole, PersonRoleBody{ID: f.member, Role: RoleOwner})
	f.apply(f.root, KindPersonRole, PersonRoleBody{ID: f.owner, Role: RoleAdmin})
	if p, _ := f.s.Person(f.member); p.Role != RoleOwner {
		t.Fatalf("member role = %s, want owner", p.Role)
	}
	f.apply(f.root, KindPersonRemove, PersonRemoveBody{ID: f.member})
}

func TestApply_DeviceOfSamePerson_AddsAndRevokes(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	second, secondID := mustKey(t), mustID(t)
	f.apply(f.memDev, KindDeviceAdd, DeviceAddBody{ID: secondID, Person: f.member, Key: second.Public(), TLS: fp("mel-2"), Name: "mel-air"})
	f.apply(second, KindDeviceRevoke, DeviceRevokeBody{ID: f.memDevID})
	if _, ok := f.s.Device(f.memDevID); ok {
		t.Fatal("revoked device is still current")
	}
	if _, ok := f.s.DeviceByTLS(fp("mem-dev")); ok {
		t.Fatal("revoked device found by TLS")
	}
	if err := f.try(f.memDev, KindDeviceRevoke, DeviceRevokeBody{ID: secondID}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("revoked device revoking = %v, want ErrNotAllowed", err)
	}
}

// TestApply_PersonRemove_RevokesDevicesAndAdminKeys also checks that a
// removed person's ID can't come back, while their identity can join again
// as a new person.
func TestApply_PersonRemove_RevokesDevicesAndAdminKeys(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	memAdmin := mustKey(t)
	f.apply(f.root, KindAdminAdd, AdminBody{Person: f.member, Key: memAdmin.Public()})
	f.apply(f.admin, KindPersonRemove, PersonRemoveBody{ID: f.member})

	if _, ok := f.s.Person(f.member); ok {
		t.Fatal("removed person is still current")
	}
	if _, ok := f.s.Device(f.memDevID); ok {
		t.Fatal("removed person's device is still current")
	}
	if f.s.IsAdminKey(memAdmin.ID()) {
		t.Fatal("removed person's admin key is still an admin key")
	}
	if err := f.try(memAdmin, KindPolicy, PolicyBody{Document: "x"}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("removed person's admin key signing = %v, want ErrNotAllowed", err)
	}
	if err := f.try(f.admin, KindPersonAdd, PersonAddBody{ID: f.member, Name: "Mel", Identity: "github:mel", Role: RoleMember}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("re-adding a removed ID = %v, want ErrInvalid", err)
	}
	f.apply(f.admin, KindPersonAdd, PersonAddBody{ID: mustID(t), Name: "Mel", Identity: "github:mel", Role: RoleMember})
}

func TestApply_RevokedDeviceThatWasAdminKey_LosesAdmin(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.root, KindAdminAdd, AdminBody{Person: f.owner, Key: f.ownerDev.Public()})
	f.apply(f.ownerDev, KindPolicy, PolicyBody{Document: "y"})
	f.apply(f.admin, KindDeviceRevoke, DeviceRevokeBody{ID: f.ownerDevID})
	if f.s.IsAdminKey(f.ownerDev.ID()) {
		t.Fatal("a revoked device's key is still an admin key")
	}
}

func TestApply_EnvRemoveThenSet_VersionMustStillGrow(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.admin, KindEnvRemove, EnvRemoveBody{Name: "dev"})
	if err := f.try(f.admin, KindEnvSet, f.envBody(1)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("env.set with an old version after remove = %v, want ErrInvalid", err)
	}
	f.apply(f.admin, KindEnvSet, f.envBody(2))
}

func TestApply_TeamRecordOnEmptyState_StartsAtSeqOne(t *testing.T) {
	t.Parallel()
	s := NewState()
	if seq, hash := s.Head(); seq != 0 || hash != "" || s.Next() != 1 || !s.Empty() {
		t.Fatalf("empty state: head %d %q, next %d", seq, hash, s.Next())
	}
	root := mustKey(t)
	r, err := Sign(root, "t", s.Next(), "", KindTeam, TeamBody{Name: "A", Root: root.Public()}, newFixture(t).now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(r); err != nil {
		t.Fatal(err)
	}
	if seq, hash := s.Head(); seq != 1 || hash != r.Hash() || s.Next() != 2 || s.Empty() {
		t.Fatalf("after team record: head %d %q, next %d", seq, hash, s.Next())
	}
}

func TestApply_BadFirstRecord_Refused(t *testing.T) {
	t.Parallel()
	root := mustKey(t)
	other := mustKey(t)
	at := newFixture(t).now
	cases := []struct {
		name string
		rec  func() Record
		want error
	}{
		{"not a team record", func() Record {
			r, _ := Sign(root, "t", 1, "", KindPolicy, PolicyBody{Document: "x"}, at)
			return r
		}, ErrChain},
		{"seq 0", func() Record {
			r, _ := Sign(root, "t", 0, "", KindTeam, TeamBody{Name: "A", Root: root.Public()}, at)
			return r
		}, ErrChain},
		{"seq 2", func() Record {
			r, _ := Sign(root, "t", 2, "", KindTeam, TeamBody{Name: "A", Root: root.Public()}, at)
			return r
		}, ErrChain},
		{"signed by another key", func() Record {
			r, _ := Sign(other, "t", 1, "", KindTeam, TeamBody{Name: "A", Root: root.Public()}, at)
			return r
		}, ErrSignature},
		{"no team", func() Record {
			r, _ := Sign(root, "", 1, "", KindTeam, TeamBody{Name: "A", Root: root.Public()}, at)
			return r
		}, ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := NewState()
			if err := s.Apply(c.rec()); !errors.Is(err, c.want) {
				t.Fatalf("Apply = %v, want %v", err, c.want)
			}
			if !s.Empty() {
				t.Fatal("a refused first record started the log")
			}
		})
	}
}
