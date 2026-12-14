package machine

import (
	"encoding/json"
	"testing"
	"time"

	"displacer.sh/displacer/internal/mesh"
	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/tunnel"
	"displacer.sh/displacer/internal/wire"
)

// enrolledAs is a machine with this name and tags in f's team.
func enrolledAs(t *testing.T, f *team, name string, tags ...string) *server {
	t.Helper()
	s := newServer(t, name, "", nil)
	f.addMachine(name, s.m.Key(), s.id.Fingerprint, tags...)
	if err := s.m.enroll(wire.CtlRecords{Team: f.id, Records: f.recs}); err != nil {
		t.Fatal(err)
	}
	return s
}

// enrolled is a machine "devbox" with tags in f's team, and the TLS
// identity of a second machine "pg" in the log.
func enrolled(t *testing.T, f *team, tags ...string) (*server, *tunnel.Identity) {
	t.Helper()
	pg := mustIdentity(t)
	f.addMachine("pg", mustKey(t).Public(), pg.Fingerprint)
	return enrolledAs(t, f, "devbox", tags...), pg
}

// credOf is v as a link credential.
func credOf(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestTeamAuth_Credentials_AdmittedByKind checks each kind of credential.
// A certificate issued at a head the machine hasn't seen yet is admitted
// only to sync.
func TestTeamAuth_Credentials_AdmittedByKind(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	s, pg := enrolled(t, f)
	mel := f.memDev
	good := f.cert(mel, time.Hour)
	ahead, _ := trust.IssueCert(f.ctl, f.id, mel.id, false, mel.tls.Fingerprint, good.Head+5, time.Now().Add(time.Hour))
	expired := f.cert(mel, -time.Minute)
	forged, _ := trust.IssueCert(mustKey(t), f.id, mel.id, false, mel.tls.Fingerprint, good.Head, time.Now().Add(time.Hour))

	tests := []struct {
		name  string
		cred  any
		fp    string
		kind  string
		owner string
	}{
		{name: "device", cred: good, fp: mel.tls.Fingerprint, kind: mesh.KindController, owner: f.member[:12]},
		{name: "certificate ahead of the log", cred: ahead, fp: mel.tls.Fingerprint, kind: mesh.KindSync},
		{name: "expired", cred: expired, fp: mel.tls.Fingerprint},
		{name: "another TLS certificate", cred: good, fp: f.ownerDev.tls.Fingerprint},
		{name: "not signed by a control key", cred: forged, fp: mel.tls.Fingerprint},
		{name: "machine of the team", cred: MachineCred{Machine: "pg"}, fp: pg.Fingerprint, kind: mesh.KindPeer},
		{name: "machine under another name", cred: MachineCred{Machine: "devbox"}, fp: pg.Fingerprint},
		{name: "machine not in the log", cred: MachineCred{Machine: "pg"}, fp: mustIdentity(t).Fingerprint},
		{name: "garbage", cred: "hello", fp: mel.tls.Fingerprint},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a, err := s.m.TeamAuth(credOf(t, tt.cred), "x", tt.fp)
			if tt.kind == "" {
				if err == nil {
					t.Fatalf("admitted as %+v", a)
				}
				return
			}
			if err != nil || a.Kind != tt.kind || a.Owner != tt.owner {
				t.Fatalf("got %+v, %v; want kind %s owner %q", a, err, tt.kind, tt.owner)
			}
		})
	}
}

// TestTeamAuth_AfterRevocation_Refused checks that revoking a device,
// removing its person or removing this machine refuses the certificates
// TeamAuth took before.
func TestTeamAuth_AfterRevocation_Refused(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		revoke func(f *team, s *server) trust.Record
	}{
		{name: "device revoked", revoke: func(f *team, _ *server) trust.Record {
			return f.add(f.admin, trust.KindDeviceRevoke, trust.DeviceRevokeBody{ID: f.memDev.id})
		}},
		{name: "person removed", revoke: func(f *team, _ *server) trust.Record {
			return f.add(f.admin, trust.KindPersonRemove, trust.PersonRemoveBody{ID: f.member})
		}},
		{name: "machine removed", revoke: func(f *team, _ *server) trust.Record {
			return f.add(f.admin, trust.KindMachineRemove, trust.MachineRemoveBody{Name: "devbox"})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newTeam(t)
			s, _ := enrolled(t, f)
			c := f.cert(f.memDev, time.Hour)
			if _, err := s.m.TeamAuth(credOf(t, c), "mel", f.memDev.tls.Fingerprint); err != nil {
				t.Fatal(err)
			}
			r := tt.revoke(f, s)
			if _, err := s.m.Log().Add([]trust.Record{r}); err != nil {
				t.Fatal(err)
			}
			if a, err := s.m.TeamAuth(credOf(t, c), "mel", f.memDev.tls.Fingerprint); err == nil {
				t.Errorf("admitted as %+v", a)
			}
		})
	}
}

// TestTeamAuth_Sync_CatchesUpThenCloses checks that a device whose
// certificate is ahead of the machine's log is let in only to send
// records. It sends only the last one, so the machine has to ask it for
// the one before. Once the log is up to the certificate the machine
// closes that session, and the device's next one is a controller.
func TestTeamAuth_Sync_CatchesUpThenCloses(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newTeam(t)
	s, _ := enrolled(t, f)
	have := len(f.recs)
	f.add(f.admin, trust.KindMachineTags, trust.MachineTagsBody{Name: "devbox", Tags: []string{"gpu"}})
	f.add(f.admin, trust.KindMachineTags, trust.MachineTagsBody{Name: "devbox", Tags: []string{"gpu", "env:dev"}})
	c := f.cert(f.memDev, time.Hour)

	sp := f.session(t, s, f.memDev, credOf(t, c))
	if err := sp.Call(ctx, wire.MStatus, struct{}{}, nil); err == nil {
		t.Error("a syncing device called the runtime")
	}
	if err := sp.Call(ctx, wire.MCtlRecords, wire.CtlRecords{Team: f.id, Records: f.recs[len(f.recs)-1:]}, nil); err != nil {
		t.Fatalf("records: %v", err)
	}
	if head, _ := s.m.Log().Head(); head != uint64(have+2) {
		t.Fatalf("head %d, want %d", head, have+2)
	}
	select {
	case <-sp.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the machine kept the sync session open after catching up")
	}
	if _, err := s.dial(t, f.memDev.tls, "mel", "", credOf(t, c)); err != nil {
		t.Fatalf("reconnect as a controller: %v", err)
	}
	a, err := s.m.TeamAuth(credOf(t, c), "mel", f.memDev.tls.Fingerprint)
	if err != nil || a.Kind != mesh.KindController {
		t.Errorf("after catching up: %+v, %v", a, err)
	}
}
