package machine

import (
	"slices"
	"testing"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

// TestEnroll_JoinCodeSession_TakesOnlyALogAddingThisMachine checks that a
// device that proves the join code may ask for the machine's key and hand
// it the team's log, and nothing else. A log is refused if its
// machine.add pairs this machine's key with another TLS certificate, or
// its TLS certificate with another key. The right log is taken, and then
// the code is gone, also after a restart.
func TestEnroll_JoinCodeSession_TakesOnlyALogAddingThisMachine(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newTeam(t)
	s := newServer(t, "devbox", "", nil)
	code := s.m.JoinCode()
	if code == "" || s.m.Team() != "" {
		t.Fatalf("a new machine: code %q, team %q", code, s.m.Team())
	}
	p, err := s.dial(t, f.ownerDev.tls, "olive", code, nil)
	if err != nil {
		t.Fatalf("dial with the join code: %v", err)
	}

	var offer wire.EnrollOffer
	if err := p.Call(ctx, wire.MEnrollOffer, nil, &offer); err != nil {
		t.Fatal(err)
	}
	if offer.Name != "devbox" || !offer.Key.Equal(s.m.Key()) || offer.TLS != s.id.Fingerprint ||
		!slices.Equal(offer.Words, trust.Words(offer.Key)) {
		t.Fatalf("offer: %+v", offer)
	}
	for _, method := range []string{wire.MStatus, wire.MRunService, wire.MIntroduce, wire.MCtlEnvPush} {
		if err := p.Call(ctx, method, struct{}{}, nil); err == nil {
			t.Errorf("an enrolling session called %s", method)
		}
	}
	if c, err := p.Dial(ctx, "", "proj", "svc", 80); err == nil {
		_ = c.Close()
		t.Error("an enrolling session dialed a service")
	}

	wrong := newTeam(t)
	wrong.addMachine("devbox", offer.Key, f.ownerDev.tls.Fingerprint)
	if err := p.Call(ctx, wire.MCtlRecords, wire.CtlRecords{Team: wrong.id, Records: wrong.recs}, nil); err == nil {
		t.Fatal("took a log whose machine.add names another TLS certificate")
	}
	wrong2 := newTeam(t)
	wrong2.addMachine("devbox", mustKey(t).Public(), offer.TLS)
	if err := p.Call(ctx, wire.MCtlRecords, wire.CtlRecords{Team: wrong2.id, Records: wrong2.recs}, nil); err == nil {
		t.Fatal("took a log whose machine.add names another key")
	}
	if s.m.Team() != "" || s.m.JoinCode() != code {
		t.Fatal("a refused log changed the machine")
	}

	f.addMachine("devbox", offer.Key, offer.TLS, "env:dev")
	if err := p.Call(ctx, wire.MCtlRecords, wire.CtlRecords{Team: f.id, Records: f.recs}, nil); err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if s.m.Team() != f.id || s.m.JoinCode() != "" || s.m.TeamName() != "Acme" {
		t.Fatalf("after enrolling: team %q, code %q", s.m.Team(), s.m.JoinCode())
	}
	if err := p.Call(ctx, wire.MEnrollOffer, nil, nil); err == nil {
		t.Error("enroll.offer answered after enrollment")
	}
	if err := p.Call(ctx, wire.MCtlRecords, wire.CtlRecords{Team: f.id, Records: f.recs}, nil); err == nil {
		t.Error("the enrolling session sent records again after enrollment")
	}
	if p2, err := s.dial(t, mustIdentity(t), "eve", code, nil); err == nil {
		_ = p2.Close()
		t.Error("the used code admitted a new session")
	}

	again, err := Open(Options{Dir: s.dir, Name: "devbox", TLS: s.id.Fingerprint, Log: discard})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.Team() != f.id || again.JoinCode() != "" {
		t.Errorf("after a restart: team %q, code %q", again.Team(), again.JoinCode())
	}
}

// TestOpen_NotInTeam_NewCodeEachStart checks that a machine restarted
// before it joined makes a new code, so the old one no longer works, and
// keeps its trust key.
func TestOpen_NotInTeam_NewCodeEachStart(t *testing.T) {
	t.Parallel()
	id := mustIdentity(t)
	dir := t.TempDir()
	a, err := Open(Options{Dir: dir, Name: "devbox", TLS: id.Fingerprint, Log: discard})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open(Options{Dir: dir, Name: "devbox", TLS: id.Fingerprint, Log: discard})
	if err != nil {
		t.Fatal(err)
	}
	if a.JoinCode() == b.JoinCode() || len(a.JoinCode()) < 22 {
		t.Errorf("codes %q and %q", a.JoinCode(), b.JoinCode())
	}
	if !a.Key().Equal(b.Key()) {
		t.Error("the trust key changed across starts")
	}
}

// TestTokenAuth_InTeam_Refused checks that once in a team, a session that
// shows a token instead of a team credential is refused, whatever token.
func TestTokenAuth_InTeam_Refused(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s := newServer(t, "devbox", "", nil)
	f.addMachine("devbox", s.m.Key(), s.id.Fingerprint)
	if err := s.m.enroll(wire.CtlRecords{Team: f.id, Records: f.recs}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.m.TokenAuth("olive", f.ownerDev.tls.Fingerprint); err == nil {
		t.Error("TokenAuth admitted a session in a team")
	}
}
