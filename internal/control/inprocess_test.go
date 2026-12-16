package control

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/trust"
)

func TestTeams_Served_Sorted(t *testing.T) {
	f := newTeam(t)
	if got := f.srv.Teams(); !slices.Equal(got, []string{f.team}) {
		t.Fatalf("Teams = %v, want [%s]", got, f.team)
	}
}

func TestWithTeam_UnknownTeam_ErrNoTeam(t *testing.T) {
	f := newTeam(t)
	err := f.srv.WithTeam(f.ctx, mustID(t), func(*Team) error { t.Fatal("fn ran"); return nil })
	if !errors.Is(err, ErrNoTeam) {
		t.Fatalf("err = %v, want ErrNoTeam", err)
	}
}

func TestWithTeam_AppendAsPerson_AppliedAndAuditedAsIdentity(t *testing.T) {
	f := newTeam(t)
	r := f.sign(f.admin, trust.KindMachineTags, trust.MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}})
	err := f.srv.WithTeam(f.ctx, f.team, func(tm *Team) error {
		p, _ := tm.State().Person(f.owner)
		return f.srv.AppendLocked(f.ctx, tm, r, PersonWho(p))
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = f.st.Apply(r)
	f.waitPushes()
	es := f.audited()
	last := es[len(es)-1]
	if last.Action != "record" || last.Actor != "olive@acme.dev" {
		t.Fatalf("last audit = %s by %s, want record by olive@acme.dev", last.Action, last.Actor)
	}
}

func TestWithTeam_RecordTrustRefuses_NotAppended(t *testing.T) {
	f := newTeam(t)
	// The member's device key isn't an admin key, so trust refuses it.
	r := f.sign(f.memDev, trust.KindMachineTags, trust.MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}})
	err := f.srv.WithTeam(f.ctx, f.team, func(tm *Team) error {
		p, _ := tm.State().Person(f.member)
		return f.srv.AppendLocked(f.ctx, tm, r, PersonWho(p))
	})
	if !errors.Is(err, trust.ErrNotAllowed) {
		t.Fatalf("err = %v, want trust.ErrNotAllowed", err)
	}
}

func TestPersonWho_NotKnownNorAdmin(t *testing.T) {
	c := PersonWho(trust.Person{Identity: "olive@acme.dev", Role: trust.RoleOwner})
	if c.Known() || c.Admin() || c.Actor() != "olive@acme.dev" {
		t.Fatalf("PersonWho: known %v admin %v actor %q", c.Known(), c.Admin(), c.Actor())
	}
}

func TestPutEnvelopeLocked_HashSigned_StoredElseRefused(t *testing.T) {
	f := newTeam(t)
	env, err := sealed.Seal("dev", 1, map[string]string{"A": "1"}, []sealed.Recipient{{ID: f.mach.ID(), Box: f.mach.Public().Box}})
	if err != nil {
		t.Fatal(err)
	}
	f.add(fpOwner, f.admin, trust.KindEnvSet, trust.EnvSetBody{Name: "dev", Recipients: env.Recipients, Version: 1, SHA256: env.Hash()})
	raw, _ := json.Marshal(env)
	other := env
	other.Data = append([]byte(nil), env.Data...)
	other.Data[0] ^= 1
	bad, _ := json.Marshal(other)

	put := func(b []byte) error {
		return f.srv.WithTeam(f.ctx, f.team, func(tm *Team) error {
			p, _ := tm.State().Person(f.owner)
			return f.srv.PutEnvelopeLocked(f.ctx, tm, PersonWho(p), "dev", 1, b)
		})
	}
	if err := put(bad); err == nil {
		t.Fatal("an envelope env.set didn't sign was stored")
	}
	if err := put(raw); err != nil {
		t.Fatal(err)
	}
	got, err := f.store.Envelope(f.ctx, f.team, "dev")
	if err != nil || got.Version != 1 {
		t.Fatalf("stored envelope: %+v, %v", got, err)
	}
}

func TestDeleteTeam_Owner_NotServedRowsGoneAuditKept(t *testing.T) {
	f := newTeam(t)
	var owner trust.Person
	_ = f.srv.WithTeam(f.ctx, f.team, func(tm *Team) error { owner, _ = tm.State().Person(f.owner); return nil })
	if err := f.srv.DeleteTeam(f.ctx, f.team, PersonWho(owner)); err != nil {
		t.Fatal(err)
	}
	if got := f.srv.Teams(); len(got) != 0 {
		t.Errorf("Teams = %v after delete", got)
	}
	if err := f.srv.WithTeam(f.ctx, f.team, func(*Team) error { return nil }); !errors.Is(err, ErrNoTeam) {
		t.Errorf("WithTeam after delete = %v, want ErrNoTeam", err)
	}
	if recs, err := f.store.Records(f.ctx, f.team, 0, 0); err != nil || len(recs) != 0 {
		t.Errorf("records after delete = %d, %v", len(recs), err)
	}
	es := f.audited()
	if last := es[len(es)-1]; last.Action != "team.delete" || last.Actor != "olive@acme.dev" {
		t.Errorf("last audit = %s by %s, want team.delete by olive@acme.dev", last.Action, last.Actor)
	}
	if err := f.srv.DeleteTeam(f.ctx, f.team, PersonWho(owner)); !errors.Is(err, ErrNoTeam) {
		t.Errorf("second delete = %v, want ErrNoTeam", err)
	}
}
