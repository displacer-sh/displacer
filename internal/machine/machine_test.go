package machine

import (
	"encoding/json"
	"errors"
	"testing"

	"displacer.sh/displacer/internal/node"
	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
)

func TestOpen_MissingOptions_Error(t *testing.T) {
	t.Parallel()
	fp := mustIdentity(t).Fingerprint
	tests := []struct {
		name string
		o    Options
	}{
		{"no directory", Options{Name: "devbox", TLS: fp}},
		{"no name", Options{Dir: t.TempDir(), TLS: fp}},
		{"no TLS fingerprint", Options{Dir: t.TempDir(), Name: "devbox"}},
		{"bad TLS fingerprint", Options{Dir: t.TempDir(), Name: "devbox", TLS: "nope"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if m, err := Open(tt.o); err == nil {
				m.Close()
				t.Fatal("opened")
			}
		})
	}
}

// TestMachine_NotInTeam_RefusesAndReportsNothing checks what a machine in
// no team says about itself and that it refuses every team check.
func TestMachine_NotInTeam_RefusesAndReportsNothing(t *testing.T) {
	t.Parallel()
	id := mustIdentity(t)
	m, err := Open(Options{Dir: t.TempDir(), Name: "devbox", TLS: id.Fingerprint, Log: discard})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.Team() != "" || m.TeamName() != "" || m.MinBuild() != "" || m.PeerCred() != nil {
		t.Errorf("team %q, name %q, min build %q, cred %s", m.Team(), m.TeamName(), m.MinBuild(), m.PeerCred())
	}
	if _, ok := m.Control(); ok {
		t.Error("Control reported a control plane")
	}
	if _, _, ok := m.Pending(); ok {
		t.Error("Pending reported a request")
	}
	if _, ok := m.Provisioned(); ok {
		t.Error("Provisioned with no credential")
	}
	if logins, err := m.TeamLogins(t.Context()); logins != nil || err != nil {
		t.Errorf("TeamLogins = %v, %v", logins, err)
	}
	other := mustIdentity(t).Fingerprint
	if _, err := m.TeamAuth(credOf(t, MachineCred{Machine: "pg"}), "pg", other); !errors.Is(err, errNoTeam) {
		t.Errorf("TeamAuth err = %v, want %v", err, errNoTeam)
	}
	if err := m.PeerCheck("pg", other); !errors.Is(err, errNoTeam) {
		t.Errorf("PeerCheck err = %v, want %v", err, errNoTeam)
	}
	op := node.Op{Owner: "a11ce0000000", Capability: policy.Run, Env: "dev"}
	if err := m.Authorize(t.Context(), &tunnel.Peer{Fingerprint: other}, op); !errors.Is(err, errNoTeam) {
		t.Errorf("Authorize err = %v, want %v", err, errNoTeam)
	}
	if _, err := m.Secrets(t.Context(), "a11ce0000000", "dev"); !errors.Is(err, errNoTeam) {
		t.Errorf("Secrets err = %v, want %v", err, errNoTeam)
	}
}

// TestPeerCred_InTeam_NamesThisMachine checks the credential a machine
// presents to the others once it's in a team, and that it stops
// presenting one once the log removes it.
func TestPeerCred_InTeam_NamesThisMachine(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s := enrolledAs(t, f, "devbox")
	var got MachineCred
	if err := json.Unmarshal(s.m.PeerCred(), &got); err != nil || got.Machine != "devbox" {
		t.Fatalf("PeerCred = %s, %v", s.m.PeerCred(), err)
	}
	if s.m.TeamName() != "Acme" {
		t.Errorf("TeamName = %q", s.m.TeamName())
	}
	r := f.add(f.admin, trust.KindMachineRemove, trust.MachineRemoveBody{Name: "devbox"})
	if _, err := s.m.Log().Add([]trust.Record{r}); err != nil {
		t.Fatal(err)
	}
	if cred := s.m.PeerCred(); cred != nil {
		t.Errorf("a removed machine presents %s", cred)
	}
}
