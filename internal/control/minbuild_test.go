package control

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"displacer.sh/displacer/internal/trust"
	"displacer.sh/displacer/internal/wire"
)

func TestCert_MinBuild_RefusesOlderBuilds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		minimum string
		build   string
		ok      bool
	}{
		{"no minimum, unnamed build", "", "", true},
		{"no minimum, dev", "", "dev", true},
		{"at the minimum", "1.4.2", "1.4.2", true},
		{"above it", "1.4.2", "1.10.0", true},
		{"below it", "1.4.2", "1.4.1", false},
		{"pre-release of it", "1.4.2", "1.4.2-rc.1", false},
		{"dev build", "1.4.2", "dev", false},
		{"commit build", "1.4.2", "a009639", false},
		{"older node sends no build", "1.4.2", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newTeam(t)
			if c.minimum != "" {
				f.add(fpOwner, f.admin, trust.KindMinBuild, trust.MinBuildBody{Build: c.minimum})
			}
			_, err := f.as(fpMember).Cert(f.ctx, f.team, c.build)
			if c.ok && err != nil {
				t.Fatalf("Cert = %v", err)
			}
			if !c.ok {
				if err == nil {
					t.Fatal("Cert issued below the minimum build")
				}
				if !strings.Contains(err.Error(), c.minimum+" or newer") {
					t.Errorf("Cert = %q: should say which version is needed", err)
				}
			}
		})
	}
}

func TestCert_MinBuildLowered_IssuesAgain(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	f.add(fpOwner, f.admin, trust.KindMinBuild, trust.MinBuildBody{Build: "2.0.0"})
	if _, err := f.as(fpMachine).Cert(f.ctx, f.team, "1.0.0"); err == nil || !strings.Contains(err.Error(), "machine devbox runs displacer 1.0.0") {
		t.Fatalf("Cert = %v, want a refusal naming the machine", err)
	}
	f.add(fpOwner, f.admin, trust.KindMinBuild, trust.MinBuildBody{Build: "1.0.0"})
	if _, err := f.as(fpMachine).Cert(f.ctx, f.team, "1.0.0"); err != nil {
		t.Fatalf("Cert after lowering = %v", err)
	}
	f.add(fpOwner, f.admin, trust.KindMinBuild, trust.MinBuildBody{Build: ""})
	if _, err := f.as(fpMachine).Cert(f.ctx, f.team, "dev"); err != nil {
		t.Fatalf("Cert after clearing = %v", err)
	}
}

// oldCaller is a control plane from before builds were sent: it decodes
// ctl.cert's params strictly, as that code did.
type oldCaller struct {
	next  Caller
	calls int
}

func (o *oldCaller) Call(ctx context.Context, method string, params, result any) error {
	o.calls++
	if p, ok := params.(wire.CtlCertParams); ok && p.Build != "" {
		return errors.New(`control: bad params: json: unknown field "build"`)
	}
	return o.next.Call(ctx, method, params, result)
}

func TestClientCert_ControlPlaneWithoutBuilds_AsksAgainWithout(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	old := &oldCaller{next: f.srv.Local(fpMember, "node")}
	c, err := (Client{C: old}).Cert(f.ctx, f.team, "1.4.2")
	if err != nil {
		t.Fatalf("Cert = %v", err)
	}
	if c.Sig == nil || old.calls != 2 {
		t.Errorf("cert %v after %d calls, want one after 2", c.Sig != nil, old.calls)
	}
}

// TestNew_StoreWithRecordFromLaterBuild_ServesRecordsOnly stores a record
// of a kind this build doesn't know, as a later control plane would have,
// and reopens the store.
func TestNew_StoreWithRecordFromLaterBuild_ServesRecordsOnly(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	future := f.sign(f.admin, "grant.v2", json.RawMessage(`{"who":"everyone"}`))
	if err := f.srv.store(f.ctx, future); err != nil {
		t.Fatal(err)
	}
	f.srv.Close()
	_ = f.store.Close()
	f.open()

	_, err := f.as(fpOwner).Cert(f.ctx, f.team, "")
	if !errors.Is(err, trust.ErrUpdate) || !strings.Contains(err.Error(), "update displacer to read this team's log") {
		t.Fatalf("Cert = %v, want a refusal saying to update", err)
	}
	next, err := trust.Sign(f.admin, f.team, future.Seq, future.Prev, trust.KindPolicy, trust.PolicyBody{Document: "x"}, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.as(fpOwner).Append(f.ctx, next); !errors.Is(err, trust.ErrUpdate) {
		t.Fatalf("Append = %v, want ErrUpdate", err)
	}
	recs, err := f.as(fpOwner).Sync(f.ctx, f.team, 0)
	if err != nil {
		t.Fatalf("Sync = %v", err)
	}
	if n := len(recs); n == 0 || recs[n-1].Hash() != future.Hash() {
		t.Errorf("Sync gave %d records, want them all with the later one last", n)
	}
}

func TestAppend_RecordFromLaterBuild_Refused(t *testing.T) {
	t.Parallel()
	f := newTeam(t)
	r := f.sign(f.admin, trust.KindMachineTags, json.RawMessage(`{"name":"devbox","schema":2,"tags":["gpu"]}`))
	if _, err := f.as(fpOwner).Append(f.ctx, r); !errors.Is(err, trust.ErrUpdate) {
		t.Fatalf("Append = %v, want ErrUpdate", err)
	}
	if _, err := f.as(fpOwner).Cert(f.ctx, f.team, ""); err != nil {
		t.Fatalf("Cert after a refused record = %v", err)
	}
}
