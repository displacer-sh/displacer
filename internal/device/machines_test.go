package device

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

func TestConfirmMachine_FakeMachine_GetsLogNamingIt(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	f := newFakeMachine(t, "devbox", "code-1")
	mi := f.add(t, d, "code-1", "env:dev")
	if mi.Addr != f.addr || !slices.Equal(mi.Tags, []string{"env:dev"}) {
		t.Errorf("machine %+v", mi)
	}
	recs := f.records()
	st := trust.NewState()
	for _, r := range recs {
		if err := st.Apply(r); err != nil {
			t.Fatalf("machine got a log that doesn't verify: %v", err)
		}
	}
	m, ok := st.MachineByTLS(f.id.Fingerprint)
	if !ok || !m.Key.Equal(f.key.Public()) || m.Name != "devbox" {
		t.Errorf("machine.add %+v doesn't name the machine's key and certificate", m)
	}
	if head, _ := d.State(); head == nil {
		t.Fatal("no state")
	}
	ms, err := d.Machines()
	if err != nil || len(ms) != 1 || ms[0].Addr != f.addr {
		t.Errorf("machines %+v, %v", ms, err)
	}
}

func TestOfferMachine_WrongCodeOrName_Refused(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	f := newFakeMachine(t, "devbox", "right")
	tests := []struct{ name, as, code string }{
		{"wrong code", "devbox", "wrong"},
		{"another name", "other", "right"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := d.OfferMachine(t.Context(), tt.as, f.addr, tt.code); err == nil {
				t.Error("offer taken")
			}
		})
	}
	if _, err := d.ConfirmMachine(t.Context(), "devbox", nil); err == nil {
		t.Error("confirmed a machine with no offer")
	}
}

func TestSetEnv_Recipients_OnlyMatchingMachinesOpen(t *testing.T) {
	t.Parallel()
	p := newPushes()
	d := soloDevice(t, p)
	dev := newFakeMachine(t, "devbox", "c1")
	dev.add(t, d, "c1", "env:dev")
	gpu := newFakeMachine(t, "gpu", "c2")
	gpu.add(t, d, "c2", "gpu")

	tags := []string{"env:dev"}
	e, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Set: map[string]string{"API_KEY": "s3cret"}, Tags: &tags})
	if err != nil {
		t.Fatal(err)
	}
	l, _ := d.teamLog()
	ce, err := d.envelope(t.Context(), l, e)
	if err != nil {
		t.Fatal(err)
	}
	var env sealed.Envelope
	if err := json.Unmarshal(ce.Envelope, &env); err != nil {
		t.Fatal(err)
	}
	if vals, err := sealed.Open(env, dev.key.BoxPrivate()); err != nil || vals["API_KEY"] != "s3cret" {
		t.Errorf("recipient machine: %v", err)
	}
	if _, err := sealed.Open(env, gpu.key.BoxPrivate()); !errors.Is(err, sealed.ErrNotRecipient) {
		t.Errorf("non-recipient machine: %v", err)
	}
	if !slices.Contains(e.Recipients, d.KeyID()) {
		t.Error("the admin's device is not a recipient")
	}
	p.waitFor(t, dev.id.Fingerprint, func(v any) bool { _, ok := v.(wire.CtlEnvelope); return ok })

	if _, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Set: map[string]string{"B": "2"}}); err != nil {
		t.Fatal(err)
	}
	e2, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Unset: []string{"API_KEY"}})
	if err != nil {
		t.Fatal(err)
	}
	vals, err := d.EnvValues(t.Context(), "dev")
	if err != nil || len(vals) != 1 || vals["B"] != "2" || e2.Version != 3 {
		t.Errorf("values %v (version %d), %v", sealed.Names(vals), e2.Version, err)
	}
}

func TestRemovePerson_MachineConnected_GetsRemoval(t *testing.T) {
	t.Parallel()
	p := newPushes()
	d := soloDevice(t, p)
	d.Start()
	f := newFakeMachine(t, "devbox", "c1")
	f.add(t, d, "c1")
	bob, err := d.ensurePerson(t.Context(), "bob@acme.dev", "Bob", trust.RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.RemovePerson(t.Context(), bob.ID); err != nil {
		t.Fatal(err)
	}
	st, _ := d.State()
	if _, ok := st.Person(bob.ID); ok {
		t.Error("person still current")
	}
	p.waitFor(t, f.id.Fingerprint, func(v any) bool {
		rs, ok := v.(wire.CtlRecords)
		return ok && slices.ContainsFunc(rs.Records, func(r trust.Record) bool { return r.Kind == trust.KindPersonRemove })
	})
	tf, _ := d.Team()
	if err := d.RemovePerson(t.Context(), tf.Person); err == nil {
		t.Error("removed yourself")
	}
}

func TestServeSync_MachineOrNot_OnlyMachineServed(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	f := newFakeMachine(t, "devbox", "c1")
	f.add(t, d, "c1")
	tf, _ := d.Team()
	params, _ := json.Marshal(wire.CtlSyncParams{Team: tf.Team, After: 2})
	machine := peerWithFP(f.id.Fingerprint)
	res, err := d.serveSync(t.Context(), machine, params)
	if err != nil {
		t.Fatal(err)
	}
	if recs := res.(wire.CtlRecords).Records; len(recs) == 0 || recs[0].Seq != 3 {
		t.Errorf("sync after 2: %+v", recs)
	}
	if _, err := d.serveSync(t.Context(), peerWithFP(d.TLS()), params); err == nil {
		t.Error("a non-machine synced")
	}
}

func TestSetMachineAddr_Addresses_SavedOrRefused(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	f := newFakeMachine(t, "devbox", "code-1")
	f.add(t, d, "code-1")
	tests := []struct {
		name, machine, addr, want string
		wantErr                   bool
	}{
		{name: "host and port", machine: "devbox", addr: "10.0.0.7:7000", want: "10.0.0.7:7000"},
		{name: "default port", machine: "devbox", addr: "10.0.0.7", want: "10.0.0.7:7443"},
		{name: "hub", machine: "devbox", addr: "hub:devbox", want: "hub:devbox"},
		{name: "not a machine", machine: "gpu", addr: "10.0.0.8", wantErr: true},
		{name: "no address", machine: "devbox", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := d.SetMachineAddr(tt.machine, tt.addr)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if tt.wantErr {
				return
			}
			ms, err := d.Machines()
			if err != nil || len(ms) != 1 || ms[0].Addr != tt.want {
				t.Errorf("machines %+v, %v; want addr %s", ms, err, tt.want)
			}
		})
	}
}
