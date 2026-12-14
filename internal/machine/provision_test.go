package machine

import (
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/provision"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// openProvisioned opens a machine in dir with a credential for f's team
// that expires at expires, its clock at *now.
func openProvisioned(t *testing.T, f *team, dir, tls string, expires time.Time, now *atomic.Pointer[time.Time],
	joined func()) (*Machine, provision.Credential) {
	t.Helper()
	cred, err := provision.New(f.root.Public().ID(), expires)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Open(Options{Dir: dir, Name: "gpu", TLS: tls, Log: discard, Provision: &cred, Joined: joined,
		Now: func() time.Time { return *now.Load() }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, cred
}

// clockAt is a clock set to at, for Options.Now, that the test can move.
func clockAt(at time.Time) *atomic.Pointer[time.Time] {
	var p atomic.Pointer[time.Time]
	p.Store(&at)
	return &p
}

// TestOpen_Provisioned_JoinsItsTeamOnce checks that a machine with a
// credential takes its code as the join code, joins the team whose root
// key it names and says so once. Then its code is spent: a restart with
// the same credential in its environment ignores it.
func TestOpen_Provisioned_JoinsItsTeamOnce(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	id, dir := mustIdentity(t), t.TempDir()
	now := clockAt(time.Now())
	var joined atomic.Int32
	m, cred := openProvisioned(t, f, dir, id.Fingerprint, time.Now().Add(time.Hour), now, func() { joined.Add(1) })
	if m.JoinCode() != cred.Code {
		t.Fatal("the credential's code isn't the join code")
	}
	if until, ok := m.Provisioned(); !ok || !until.Equal(cred.Expires) {
		t.Errorf("Provisioned = %v, %v", until, ok)
	}
	if _, err := m.TokenAuth("olive", f.ownerDev.tls.Fingerprint); err != nil {
		t.Fatalf("TokenAuth before joining: %v", err)
	}
	f.addMachine("gpu", m.Key(), id.Fingerprint)
	if _, err := m.records(t.Context(), enrolling(), wireRecords(f)); err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if m.Team() != f.id || m.JoinCode() != "" || joined.Load() != 1 {
		t.Fatalf("after joining: team %q, code %q, joined %d", m.Team(), m.JoinCode(), joined.Load())
	}
	if _, ok := m.Provisioned(); ok {
		t.Error("still waiting with a spent credential")
	}
	if _, err := m.TokenAuth("eve", f.memDev.tls.Fingerprint); !errors.Is(err, errCodeUsed) {
		t.Errorf("the spent code: TokenAuth err = %v, want %v", err, errCodeUsed)
	}
	m.Close()
	again, _ := openProvisioned(t, f, dir, id.Fingerprint, time.Now().Add(time.Hour), now, nil)
	if again.Team() != f.id || again.JoinCode() != "" {
		t.Errorf("after a restart: team %q, code %q", again.Team(), again.JoinCode())
	}
}

// TestOpen_ProvisionedOtherTeamsLog_Refused checks that someone who
// learned the code can't make the machine join another team: the log must
// chain to the root key the credential names.
func TestOpen_ProvisionedOtherTeamsLog_Refused(t *testing.T) {
	t.Parallel()
	f, other := newTeam(t), newTeam(t)
	id := mustIdentity(t)
	m, _ := openProvisioned(t, f, t.TempDir(), id.Fingerprint, time.Now().Add(time.Hour), clockAt(time.Now()), nil)
	other.addMachine("gpu", m.Key(), id.Fingerprint)
	if _, err := m.records(t.Context(), enrolling(), wireRecords(other)); err == nil {
		t.Fatal("took another team's log")
	}
	if m.Team() != "" || m.JoinCode() == "" {
		t.Error("a refused log changed the machine")
	}
}

// TestOpen_ProvisionExpired_Refused checks a credential that expires an
// hour after start. In each case the machine starts at opened and a device
// shows up at checked. A credential expired at start falls back to a code
// of the machine's own (wantOwnCode). One that expires while the machine
// waits refuses the device.
func TestOpen_ProvisionExpired_Refused(t *testing.T) {
	t.Parallel()
	start := time.Now()
	tests := []struct {
		name            string
		opened, checked time.Duration
		wantOwnCode     bool
	}{
		{"expired before the agent started", 2 * time.Hour, 2 * time.Hour, true},
		{"expired while the agent waited", 0, 2 * time.Hour, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newTeam(t)
			id := mustIdentity(t)
			now := clockAt(start.Add(tt.opened))
			m, cred := openProvisioned(t, f, t.TempDir(), id.Fingerprint, start.Add(time.Hour), now, nil)
			if own := m.JoinCode() != cred.Code; own != tt.wantOwnCode {
				t.Fatalf("own code = %v, want %v", own, tt.wantOwnCode)
			}
			if tt.wantOwnCode {
				if _, ok := m.Provisioned(); ok || m.JoinCode() == "" {
					t.Error("an expired credential is still waited on")
				}
				return
			}
			now.Store(ptr(start.Add(tt.checked)))
			if _, err := m.TokenAuth("olive", f.ownerDev.tls.Fingerprint); !errors.Is(err, errCodeOld) {
				t.Errorf("TokenAuth err = %v, want %v", err, errCodeOld)
			}
			f.addMachine("gpu", m.Key(), id.Fingerprint)
			if _, err := m.records(t.Context(), enrolling(), wireRecords(f)); !errors.Is(err, errCodeOld) {
				t.Errorf("enroll err = %v, want %v", err, errCodeOld)
			}
		})
	}
}

// ptr is a pointer to a copy of v.
func ptr[T any](v T) *T { return &v }

// wireRecords is f's whole log as ctl.records params.
func wireRecords(f *team) json.RawMessage {
	b, err := json.Marshal(wire.CtlRecords{Team: f.id, Records: f.recs})
	if err != nil {
		f.t.Fatal(err)
	}
	return b
}

// enrolling is a session that proved the join code, as records sees it.
func enrolling() *tunnel.Peer {
	return &tunnel.Peer{Name: "olive", Auth: tunnel.Auth{Kind: mesh.KindEnroll}}
}
