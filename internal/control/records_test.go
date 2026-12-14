package control

import (
	"errors"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

func TestAppend_Genesis_AnyoneOnceOnly(t *testing.T) {
	t.Parallel()
	f := newServer(t)
	f.team, f.st = mustID(t), trust.NewState()
	root := mustKey(t)
	first := f.sign(root, trust.KindTeam, trust.TeamBody{Name: "Acme", Root: root.Public()})
	if err := f.try(fpNobody, first); err != nil {
		t.Fatalf("genesis by an unknown caller: %v", err)
	}
	info, err := f.as(fpNobody).Info(f.ctx, f.team)
	if err != nil || !info.Serves || info.KeyID != f.key.ID() {
		t.Fatalf("info = %+v, %v", info, err)
	}

	other := mustKey(t)
	again, err := trust.Sign(other, f.team, 1, "", trust.KindTeam, trust.TeamBody{Name: "Evil", Root: other.Public()}, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.as(fp("someone")).Append(f.ctx, again); err == nil {
		t.Fatal("a second genesis for the same team was taken")
	}
	r, _ := trust.Sign(other, mustID(t), 2, "x", trust.KindPolicy, trust.PolicyBody{Document: "grants: []\n"}, f.now)
	if _, err := f.as(fpNobody).Append(f.ctx, r); !errors.Is(errFrom(err), ErrNoTeam) {
		t.Fatalf("record for an unknown team: %v", err)
	}
	bad, _ := trust.Sign(other, "acme", 1, "", trust.KindTeam, trust.TeamBody{Name: "Acme", Root: other.Public()}, f.now)
	if _, err := f.as(fpNobody).Append(f.ctx, bad); err == nil {
		t.Fatal("team ID acme was taken")
	}
}

// errFrom maps a Local call's error back to the sentinel by its text.
func errFrom(err error) error {
	for _, e := range []error{ErrNoTeam, ErrNotAllowed} {
		if err != nil && strings.Contains(err.Error(), e.Error()) {
			return e
		}
	}
	return err
}

func TestAppend_ByCaller_RightsComeFromTrust(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	extra := mustKey(t)
	for _, tc := range []struct {
		name   string
		caller string
		key    func() trust.Key
		kind   string
		body   any
		ok     bool
	}{
		{"member signs a person.add", fpMember, func() trust.Key { return f.memDev }, trust.KindPersonAdd,
			trust.PersonAddBody{ID: mustID(t), Name: "Zed", Identity: "zed@acme.dev", Role: trust.RoleAdmin}, false},
		{"member adds their own second device", fpMember, func() trust.Key { return f.memDev }, trust.KindDeviceAdd,
			trust.DeviceAddBody{ID: mustID(t), Person: f.member, Key: extra.Public(), TLS: fp("mel-2"), Name: "mel-2"}, true},
		{"admin-signed record carried by a member", fpMember, func() trust.Key { return f.admin }, trust.KindMachineTags,
			trust.MachineTagsBody{Name: "devbox", Tags: []string{"env:dev", "gpu"}}, true},
		{"machine may not append", fpMachine, func() trust.Key { return f.admin }, trust.KindMachineTags,
			trust.MachineTagsBody{Name: "devbox", Tags: []string{"env:dev"}}, false},
		{"unknown caller may not append", fpNobody, func() trust.Key { return f.admin }, trust.KindMachineTags,
			trust.MachineTagsBody{Name: "devbox", Tags: []string{"env:dev"}}, false},
		{"admin appends", fpOwner, func() trust.Key { return f.admin }, trust.KindPersonRole,
			trust.PersonRoleBody{ID: f.member, Role: trust.RoleViewer}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := f.try(tc.caller, f.sign(tc.key(), tc.kind, tc.body))
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, want ok %v", err, tc.ok)
			}
		})
	}
	seq, _, _, err := f.store.Head(f.ctx, f.team)
	if err != nil || seq != f.head() {
		t.Fatalf("store head %d, %v; want %d", seq, err, f.head())
	}
}

func TestAppend_PolicyThatDoesNotParse_Refused(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	for _, doc := range []string{"bogus: 1\n", "grants:\n  - who: [role:member]\n    machines: ['*']\n    can: [fly]\n"} {
		if err := f.try(fpOwner, f.sign(f.admin, trust.KindPolicy, trust.PolicyBody{Document: doc})); err == nil {
			t.Errorf("policy %q was taken", doc)
		}
	}
	f.add(fpOwner, f.admin, trust.KindPolicy, trust.PolicyBody{Document: "grants: []\n"})
}

func TestAppend_Taken_PushesToOtherNodes(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	f.waitPushes()
	before := map[string]int{}
	f.pushMu.Lock()
	for k, v := range f.pushed {
		before[k] = v
	}
	f.pushMu.Unlock()
	f.add(fpOwner, f.admin, trust.KindMachineTags, trust.MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}})
	f.waitPushes()
	if f.pushed[fpMember]-before[fpMember] != 1 || f.pushed[fpMachine]-before[fpMachine] != 1 {
		t.Fatalf("pushed %v (before %v)", f.pushed, before)
	}
	if f.pushed[fpOwner] != before[fpOwner] {
		t.Fatal("pushed back to the Appender")
	}
}

func TestSync_ByCaller_TeamNodesOnly(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	for _, caller := range []string{fpOwner, fpMember, fpMachine} {
		recs, err := f.as(caller).Sync(f.ctx, f.team, 2)
		if err != nil || uint64(len(recs)) != f.head()-2 || recs[0].Seq != 3 {
			t.Fatalf("sync as %s: %d records, %v", caller[:6], len(recs), err)
		}
	}
	if _, err := f.as(fpNobody).Sync(f.ctx, f.team, 0); !errors.Is(errFrom(err), ErrNotAllowed) {
		t.Fatalf("unknown caller synced: %v", err)
	}
}

func TestCert_CurrentNode_IssuedAndVerifies(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	for _, caller := range []string{fpOwner, fpMachine} {
		c, err := f.as(caller).Cert(f.ctx, f.team, "")
		if err != nil {
			t.Fatal(err)
		}
		if !c.NotAfter.Equal(f.now.Add(DefaultCertTTL)) || c.Head != f.head() {
			t.Fatalf("cert %+v", c)
		}
		if _, err := f.st.VerifyCert(c, caller, f.now); err != nil {
			t.Fatalf("VerifyCert: %v", err)
		}
	}
}

func TestCert_IneligibleCaller_Refused(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		setup  func(f *fixture) Caller
		reason string
	}{
		{"revoked device", func(f *fixture) Caller {
			f.add(fpOwner, f.admin, trust.KindDeviceRevoke, trust.DeviceRevokeBody{ID: f.memDevID})
			return f.srv.Local(fpMember, "node")
		}, ""},
		{"removed person", func(f *fixture) Caller {
			f.add(fpOwner, f.admin, trust.KindPersonRemove, trust.PersonRemoveBody{ID: f.member})
			return f.srv.Local(fpMember, "node")
		}, ""},
		{"unknown caller", func(f *fixture) Caller { return f.srv.Local(fpNobody, "node") }, ""},
		{"control key removed", func(f *fixture) Caller {
			f.add(fpOwner, f.admin, trust.KindControlRemove, trust.ControlRemoveBody{Key: f.key.ID()})
			return f.srv.Local(fpOwner, "node")
		}, "control key"},
		{"another control plane's key", func(f *fixture) Caller {
			f.srv.Close()
			srv, err := New(f.ctx, Options{Store: f.store, Key: mustKey(f.t), Log: f.srv.o.Log})
			if err != nil {
				f.t.Fatal(err)
			}
			f.t.Cleanup(srv.Close)
			return srv.Local(fpOwner, "x")
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newTeam(t)
			_, err := (Client{C: c.setup(f)}).Cert(f.ctx, f.team, "")
			if err == nil {
				t.Fatal("certificate issued")
			}
			if !strings.Contains(err.Error(), c.reason) {
				t.Errorf("Cert = %v, want it to say %q", err, c.reason)
			}
		})
	}
}

func TestNew_SameStore_RestoresState(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	f.add(fpOwner, f.admin, trust.KindPolicy, trust.PolicyBody{Document: "grants: []\n"})
	f.srv.Close()
	if err := f.store.Close(); err != nil {
		t.Fatal(err)
	}
	f.open()
	c, err := f.as(fpMember).Cert(f.ctx, f.team, "")
	if err != nil || c.Head != f.head() {
		t.Fatalf("after restart: %+v, %v", c, err)
	}
	f.add(fpOwner, f.admin, trust.KindMachineTags, trust.MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}})
	if err := f.try(fpMember, f.sign(f.memDev, trust.KindPersonRole, trust.PersonRoleBody{ID: f.member, Role: trust.RoleOwner})); err == nil {
		t.Fatal("after restart a member made themselves owner")
	}
}

func TestServer_UnknownCaller_OnlyInfoAnswered(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	c := f.as(fpNobody)
	team := f.team
	refused := map[string]func() error{
		wire.MCtlSync:   func() error { _, err := c.Sync(f.ctx, team, 0); return err },
		wire.MCtlCert:   func() error { _, err := c.Cert(f.ctx, team, ""); return err },
		wire.MCtlEnvGet: func() error { _, err := c.EnvGet(f.ctx, team, "dev"); return err },
		wire.MCtlEnvPut: func() error { return c.EnvPut(f.ctx, wire.CtlEnvPutParams{Team: team, Env: "dev", Version: 1}) },
		wire.MCtlAppend: func() error {
			_, err := c.Append(f.ctx, f.sign(f.admin, trust.KindPolicy, trust.PolicyBody{Document: "grants: []\n"}))
			return err
		},
	}
	for m, call := range refused {
		if err := call(); err == nil {
			t.Errorf("%s: unknown caller allowed", m)
		}
	}
	if _, err := c.Info(f.ctx, team); err != nil {
		t.Errorf("info: %v", err)
	}
	for _, e := range f.audited() {
		if e.Action == "refused" && !strings.HasPrefix(e.Actor, "tls:") {
			t.Errorf("refusal audited as %q", e.Actor)
		}
	}
}
