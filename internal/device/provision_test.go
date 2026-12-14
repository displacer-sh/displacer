package device

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// clockedDevice is a team of one whose clock reads *now.
func clockedDevice(t *testing.T, now *atomic.Pointer[time.Time]) *Device {
	t.Helper()
	d := openDevice(t, t.TempDir(), identity(t), Options{Now: func() time.Time { return *now.Load() }})
	if err := d.Create(t.Context(), CreateOptions{Name: "personal", Identity: "olive@acme.dev"}); err != nil {
		t.Fatal(err)
	}
	return d
}

func clock(at time.Time) *atomic.Pointer[time.Time] {
	var p atomic.Pointer[time.Time]
	p.Store(&at)
	return &p
}

// The machine `machine new` made a credential for is added with its tags
// once it shows up holding the code, and the credential is spent.
func TestAddPending_MachineHoldsCode_AddedOnce(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	cred, err := d.NewPending("gpu", time.Hour, []string{"gpu", "env:dev"})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := d.State()
	if cred.Root != st.Root().ID() {
		t.Errorf("credential root %s, team root %s", cred.Root, st.Root().ID())
	}
	f := newFakeMachine(t, "gpu", cred.Code)
	mi, err := d.addPending(t.Context(), "gpu", f.addr)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mi.Tags, []string{"env:dev", "gpu"}) {
		t.Errorf("tags %v", mi.Tags)
	}
	st, _ = d.State()
	if m, ok := st.MachineByTLS(f.id.Fingerprint); !ok || !m.Key.Equal(f.key.Public()) {
		t.Error("the machine isn't in the team with its key and certificate")
	}
	if len(f.records()) == 0 {
		t.Error("the machine got no log")
	}
	if ps, _ := d.PendingMachines(); len(ps) != 0 {
		t.Errorf("still pending: %+v", ps)
	}
	if _, err := d.addPending(t.Context(), "gpu", f.addr); err == nil {
		t.Error("the spent credential added the machine again")
	}
	if _, err := d.NewPending("gpu", time.Hour, nil); err == nil {
		t.Error("made a credential for a machine the team has")
	}
}

// A server that doesn't hold the code (another one that took the name on
// the hub) fails the handshake: nothing is signed and the credential waits.
func TestAddPending_ImpostorWithoutCode_Refused(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	if _, err := d.NewPending("gpu", time.Hour, nil); err != nil {
		t.Fatal(err)
	}
	impostor := newFakeMachine(t, "gpu", "a-code-it-guessed")
	if _, err := d.addPending(t.Context(), "gpu", impostor.addr); err == nil {
		t.Fatal("added a machine that doesn't hold the code")
	}
	st, _ := d.State()
	if len(st.Machines()) != 0 || len(impostor.records()) != 0 {
		t.Error("the impostor was signed in or got the log")
	}
	if ps, _ := d.PendingMachines(); len(ps) != 1 {
		t.Errorf("pending = %+v, want the credential still waiting", ps)
	}
}

func TestNewPending_BadInput_Refused(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	if _, err := d.NewPending("taken", time.Hour, nil); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, machine string
		ttl           time.Duration
		tags          []string
		want          string
	}{
		{"bad name", "-gpu", time.Hour, nil, "not valid"},
		{"too short", "gpu", time.Second, nil, "lasts from"},
		{"too long", "gpu", 30 * 24 * time.Hour, nil, "lasts from"},
		{"bad tag", "gpu", time.Hour, []string{"Not A Tag"}, "tag"},
		{"already waiting", "taken", time.Hour, nil, "machine cancel taken"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := d.NewPending(tt.machine, tt.ttl, tt.tags)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to say %q", err, tt.want)
			}
		})
	}
}

func TestPendingMachines_ExpiredOrCancelled_Gone(t *testing.T) {
	t.Parallel()
	start := time.Now()
	now := clock(start)
	d := clockedDevice(t, now)
	cred, err := d.NewPending("old", time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.NewPending("cancelled", time.Hour, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.CancelPending("cancelled"); err != nil {
		t.Fatal(err)
	}
	if err := d.CancelPending("cancelled"); err == nil {
		t.Error("cancelled a credential twice")
	}
	ps, _ := d.PendingMachines()
	if len(ps) != 1 || ps[0].Name != "old" || !ps[0].Expires.Equal(cred.Expires) {
		t.Fatalf("pending = %+v", ps)
	}
	f := newFakeMachine(t, "cancelled", "x")
	if _, err := d.addPending(t.Context(), "cancelled", f.addr); err == nil {
		t.Error("a cancelled credential added a machine")
	}

	later := start.Add(2 * time.Hour)
	now.Store(&later)
	if ps, _ := d.PendingMachines(); len(ps) != 0 {
		t.Errorf("an expired credential is still pending: %+v", ps)
	}
	old := newFakeMachine(t, "old", cred.Code)
	if _, err := d.addPending(t.Context(), "old", old.addr); err == nil {
		t.Error("an expired credential added a machine")
	}
	st, _ := d.State()
	if len(st.Machines()) != 0 {
		t.Errorf("machines %v", st.Machines())
	}
}

// A credential needs the admin's key, as adding a machine does.
func TestNewPending_NoTeam_Refused(t *testing.T) {
	t.Parallel()
	d := openDevice(t, t.TempDir(), identity(t), Options{})
	if _, err := d.NewPending("gpu", time.Hour, nil); err == nil {
		t.Error("made a credential with no team")
	}
}
