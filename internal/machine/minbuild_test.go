package machine

import (
	"strings"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/trust"
)

// setMinBuild signs the team's minimum build and gives it to s.
func (f *team) setMinBuild(t *testing.T, s *server, build string) {
	t.Helper()
	r := f.add(f.admin, trust.KindMinBuild, trust.MinBuildBody{Build: build})
	if _, err := s.m.log.Add([]trust.Record{r}); err != nil {
		t.Fatal(err)
	}
}

// TestTeamAuth_BelowMinBuild_RefusesUntilLowered checks that a machine
// below the team's minimum build refuses devices and machines, and tells
// the connecting device why. A certificate ahead of the log may still
// bring records, so a lowered minimum reaches the machine.
func TestTeamAuth_BelowMinBuild_RefusesUntilLowered(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s, pg := enrolled(t, f)
	s.m.o.Build = "1.4.0"
	mel := f.memDev

	f.setMinBuild(t, s, "1.5.0")
	if got := s.m.MinBuild(); got != "1.5.0" {
		t.Fatalf("MinBuild = %q, want the team's", got)
	}
	_, err := s.m.TeamAuth(credOf(t, f.cert(mel, time.Hour)), "x", mel.tls.Fingerprint)
	if err == nil || !strings.Contains(err.Error(), "machine devbox runs displacer 1.4.0, and this team needs 1.5.0 or newer") {
		t.Fatalf("TeamAuth = %v, want a refusal naming both versions", err)
	}
	if _, err := s.m.TeamAuth(credOf(t, MachineCred{Machine: "pg"}), "pg", pg.Fingerprint); err == nil {
		t.Error("admitted another machine below the minimum build")
	}
	if _, err := s.dial(t, mel.tls, "dev-mel", "", credOf(t, f.cert(mel, time.Hour))); err == nil || !strings.Contains(err.Error(), "1.5.0 or newer") {
		t.Errorf("dial = %v, want the refusal", err)
	}
	ahead, _ := trust.IssueCert(f.ctl, f.id, mel.id, false, mel.tls.Fingerprint, f.cert(mel, time.Hour).Head+1, time.Now().Add(time.Hour))
	if a, err := s.m.TeamAuth(credOf(t, ahead), "x", mel.tls.Fingerprint); err != nil || a.Kind != mesh.KindSync {
		t.Fatalf("TeamAuth ahead = %+v, %v; want a sync session", a, err)
	}

	f.setMinBuild(t, s, "1.4.0")
	if a, err := s.m.TeamAuth(credOf(t, f.cert(mel, time.Hour)), "x", mel.tls.Fingerprint); err != nil || a.Kind != mesh.KindController {
		t.Fatalf("TeamAuth after lowering = %+v, %v", a, err)
	}
	if err := s.m.PeerCheck("pg", pg.Fingerprint); err != nil {
		t.Errorf("PeerCheck after lowering = %v", err)
	}
}

// TestTeamAuth_DevBuildWithMinBuild_Refused checks that a dev build is
// admitted with no minimum and refused below any.
func TestTeamAuth_DevBuildWithMinBuild_Refused(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s, _ := enrolled(t, f)
	s.m.o.Build = "dev"
	mel := f.memDev
	if _, err := s.m.TeamAuth(credOf(t, f.cert(mel, time.Hour)), "x", mel.tls.Fingerprint); err != nil {
		t.Fatalf("TeamAuth with no minimum = %v", err)
	}
	f.setMinBuild(t, s, "0.0.1")
	if _, err := s.m.TeamAuth(credOf(t, f.cert(mel, time.Hour)), "x", mel.tls.Fingerprint); err == nil {
		t.Fatal("a dev build was admitted with a minimum set")
	}
}
