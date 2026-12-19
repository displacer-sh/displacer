package device

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"displacer.sh/displacer/internal/sealed"
	"displacer.sh/displacer/internal/trust"
)

func TestRemoveMachine_SealedToIt_ResealedWithoutIt(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, newPushes())
	devbox := newFakeMachine(t, "devbox", "c1")
	devbox.add(t, d, "c1")
	gpu := newFakeMachine(t, "gpu", "c2")
	gpu.add(t, d, "c2")
	before, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Set: map[string]string{"API_KEY": "s3cret"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(before.Recipients, devbox.key.ID()) {
		t.Fatal("devbox isn't a recipient to begin with")
	}

	if err := d.RemoveMachine(t.Context(), "devbox"); err != nil {
		t.Fatal(err)
	}

	st, _ := d.State()
	after, _ := st.Env("dev")
	tests := []struct {
		name string
		ok   bool
	}{
		{"a new version", after.Version == before.Version+1},
		{"the removed machine isn't a recipient", !slices.Contains(after.Recipients, devbox.key.ID())},
		{"the other machine still is", slices.Contains(after.Recipients, gpu.key.ID())},
		{"the admin still is", slices.Contains(after.Recipients, d.KeyID())},
	}
	for _, tt := range tests {
		if !tt.ok {
			t.Error(tt.name)
		}
	}
	l, _ := d.teamLog()
	ce, err := d.envelope(t.Context(), l, after)
	if err != nil {
		t.Fatal(err)
	}
	var env sealed.Envelope
	if err := json.Unmarshal(ce.Envelope, &env); err != nil {
		t.Fatal(err)
	}
	if _, err := sealed.Open(env, devbox.key.BoxPrivate()); !errors.Is(err, sealed.ErrNotRecipient) {
		t.Errorf("the removed machine opens the new envelope: %v", err)
	}
	if vals, err := d.EnvValues(t.Context(), "dev"); err != nil || vals["API_KEY"] != "s3cret" {
		t.Errorf("values after the re-seal: %v", err)
	}
}

func TestAddAdminKey_EnvSetBefore_ResealedToTheKey(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, newPushes())
	before, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Set: map[string]string{"API_KEY": "s3cret"}})
	if err != nil {
		t.Fatal(err)
	}
	browser, err := trust.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	st, _ := d.State()
	owner := st.People()[0].ID

	if err := d.AddAdminKey(t.Context(), owner, browser.Public()); err != nil {
		t.Fatal(err)
	}

	st, _ = d.State()
	after, _ := st.Env("dev")
	if after.Version != before.Version+1 || !slices.Contains(after.Recipients, browser.ID()) {
		t.Fatalf("dev after admin.add: version %d -> %d, recipients %v", before.Version, after.Version, after.Recipients)
	}
	l, _ := d.teamLog()
	ce, err := d.envelope(t.Context(), l, after)
	if err != nil {
		t.Fatal(err)
	}
	var env sealed.Envelope
	if err := json.Unmarshal(ce.Envelope, &env); err != nil {
		t.Fatal(err)
	}
	if vals, err := sealed.Open(env, browser.BoxPrivate()); err != nil || vals["API_KEY"] != "s3cret" {
		t.Errorf("the new key opens the envelope: %v, %v", vals, err)
	}

	if err := d.AddAdminKey(t.Context(), owner, browser.Public()); err == nil {
		st, _ = d.State()
		if again, _ := st.Env("dev"); again.Version != after.Version {
			t.Errorf("re-sealed an environment already sealed to the key: version %d -> %d", after.Version, again.Version)
		}
	}
}

func TestRemoveMachine_NotARecipient_NoNewVersion(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, newPushes())
	devbox := newFakeMachine(t, "devbox", "c1")
	devbox.add(t, d, "c1", "env:dev")
	gpu := newFakeMachine(t, "gpu", "c2")
	gpu.add(t, d, "c2", "gpu")
	tags := []string{"env:dev"}
	before, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Set: map[string]string{"A": "1"}, Tags: &tags})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveMachine(t.Context(), "gpu"); err != nil {
		t.Fatal(err)
	}
	st, _ := d.State()
	if after, _ := st.Env("dev"); after.Version != before.Version {
		t.Errorf("re-sealed an environment the machine wasn't in: version %d -> %d", before.Version, after.Version)
	}
}

// TestReseal_MachineAddedOrTaggedLater_Reached checks that an environment
// set before a machine joined, or before it had the tag the environment
// names, is sealed to it once it does, with no `env set` run again.
func TestReseal_MachineAddedOrTaggedLater_Reached(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, newPushes())
	tags := []string{"env:dev"}
	if _, err := d.SetEnv(t.Context(), EnvChange{Name: "dev", Set: map[string]string{"A": "1"}, Tags: &tags}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SetEnv(t.Context(), EnvChange{Name: "all", Set: map[string]string{"B": "2"}}); err != nil {
		t.Fatal(err)
	}
	devbox := newFakeMachine(t, "devbox", "c1")
	devbox.add(t, d, "c1")
	if err := d.TagMachine(t.Context(), "devbox", []string{"env:dev"}); err != nil {
		t.Fatal(err)
	}
	st, _ := d.State()
	for _, name := range []string{"all", "dev"} {
		e, _ := st.Env(name)
		if !slices.Contains(e.Recipients, devbox.key.ID()) {
			t.Errorf("%s isn't sealed to devbox: %v", name, e.Recipients)
		}
		if vals, err := d.EnvValues(t.Context(), name); err != nil || len(vals) != 1 {
			t.Errorf("%s values after the re-seal = %v, %v", name, vals, err)
		}
	}
}
