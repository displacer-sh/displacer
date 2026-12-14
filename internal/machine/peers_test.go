package machine

import (
	"bufio"
	"testing"
	"time"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// TestPeerCheck_TeamMachines_IntroducedAndConnect checks that two
// machines of a team, introduced by a person's device, admit each other by
// the log (the machine credential), and a peer reaches the introducer's
// project. A node that isn't a machine of the team can't be introduced.
// Once devbox is removed from the team, pg refuses it, with its credential
// or as an introduced peer without one.
func TestPeerCheck_TeamMachines_IntroducedAndConnect(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newTeam(t)
	a := enrolledAs(t, f, "devbox")
	b := enrolledAs(t, f, "pg")
	if _, err := a.m.Log().Add(f.recs); err != nil {
		t.Fatal(err)
	}
	cred := credOf(t, f.cert(f.ownerDev, time.Hour))
	pa := f.session(t, a, f.ownerDev, cred)
	pb := f.session(t, b, f.ownerDev, cred)

	rogue := mustIdentity(t)
	if err := pa.Call(ctx, wire.MIntroduce, wire.Intro{Name: "rogue", Fingerprint: rogue.Fingerprint}, nil); err == nil {
		t.Error("a node outside the team was introduced")
	}
	if err := pb.Call(ctx, wire.MIntroduce, wire.Intro{Name: "devbox", Fingerprint: a.id.Fingerprint}, nil); err != nil {
		t.Fatal(err)
	}
	if err := pa.Call(ctx, wire.MIntroduce, wire.Intro{Name: "pg", Fingerprint: b.id.Fingerprint,
		Addrs: []string{b.addr}, Initiator: true}, nil); err != nil {
		t.Fatal(err)
	}
	c, err := a.mesh.Dial(ctx, "pg", f.owner[:tunnel.OwnerIDLen], "p", "svc", 80)
	if err != nil {
		t.Fatalf("devbox dial pg: %v", err)
	}
	defer func() { _ = c.Close() }()
	if _, err := c.Write([]byte("ping\n")); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(c).ReadString('\n'); err != nil || line != "ping\n" {
		t.Fatalf("echo: %q, %v", line, err)
	}

	r := f.add(f.admin, trust.KindMachineRemove, trust.MachineRemoveBody{Name: "devbox"})
	if _, err := b.m.Log().Add([]trust.Record{r}); err != nil {
		t.Fatal(err)
	}
	for _, cred := range [][]byte{credOf(t, MachineCred{Machine: "devbox"}), nil} {
		if p, err := b.dial(t, a.id, "devbox", "", cred); err == nil {
			_ = p.Close()
			t.Errorf("pg admitted a removed machine (credential %s)", cred)
		}
	}
}
