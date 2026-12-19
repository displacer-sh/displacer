package device

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"displacer.sh/displacer/internal/policy"
	"displacer.sh/displacer/internal/trust"
)

func TestCreate_TeamOfOne_RecordsVerifyAndCertIs24h(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	st, recs, err := trust.LoadLog(filepath.Join(d.o.Dir, logFile))
	if err != nil {
		t.Fatalf("log doesn't verify: %v", err)
	}
	var kinds []string
	for _, r := range recs {
		kinds = append(kinds, r.Kind)
	}
	want := []string{trust.KindTeam, trust.KindPersonAdd, trust.KindDeviceAdd, trust.KindAdminAdd, trust.KindControlKey, trust.KindPolicy}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("records %v, want %v", kinds, want)
	}
	tf, _ := d.Team()
	if p, ok := st.Person(tf.Person); !ok || p.Role != trust.RoleOwner || p.Identity != "olive@acme.dev" {
		t.Errorf("owner %+v", p)
	}
	dev, ok := st.DeviceByTLS(d.TLS())
	if !ok || dev.ID != tf.Device || dev.Key.ID() != d.KeyID() {
		t.Errorf("device %+v", dev)
	}
	if !st.IsAdminKey(d.KeyID()) {
		t.Error("device key is not an admin key")
	}
	if !tf.Control.Embedded || !st.IsControlKey(d.ctl.key.ID()) {
		t.Error("embedded control plane's key is not the team's control key")
	}
	pol, err := policy.Parse(st.Policy())
	if err != nil || !reflect.DeepEqual(pol, policy.Default()) {
		t.Errorf("policy %+v, %v; want the default", pol, err)
	}

	var cert trust.Cert
	if err := json.Unmarshal(d.Cred(), &cert); err != nil {
		t.Fatalf("cred: %v", err)
	}
	now := time.Now()
	if _, err := st.VerifyCert(cert, d.TLS(), now); err != nil {
		t.Errorf("cred refused: %v", err)
	}
	if left := cert.NotAfter.Sub(now); left < 23*time.Hour || left > 24*time.Hour {
		t.Errorf("certificate lasts %s, want 24h", left)
	}
	for _, f := range []string{deviceKeyFile, rootKeyFile, logFile, teamFile} {
		if info, err := os.Stat(filepath.Join(d.o.Dir, f)); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, info.Mode(), err)
		}
	}
	if info, _ := os.Stat(filepath.Join(d.o.Dir, controlDir)); info.Mode().Perm() != 0o700 {
		t.Errorf("control dir mode %v", info.Mode())
	}
}

func TestOpen_Restart_ReloadsTeamAndControlPlane(t *testing.T) {
	t.Parallel()
	id := identity(t)
	dir := t.TempDir()
	d, err := Open(t.Context(), Options{Dir: dir, Identity: id, Name: "laptop", Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Create(t.Context(), CreateOptions{Name: "personal", Identity: "olive@acme.dev"}); err != nil {
		t.Fatal(err)
	}
	before, _ := d.Team()
	key := d.KeyID()
	d.Close()

	d2 := openDevice(t, dir, id, Options{})
	after, ok := d2.Team()
	if !ok || after != before || d2.KeyID() != key {
		t.Fatalf("after restart %+v (in team %v), want %+v", after, ok, before)
	}
	if _, err := d2.RenewCert(t.Context()); err != nil {
		t.Errorf("certificate after restart: %v", err)
	}
	if err := d2.SetPolicy(t.Context(), "grants: []\n"); err != nil {
		t.Errorf("append after restart: %v", err)
	}
}

func TestCreate_BadIdentity_Refused(t *testing.T) {
	t.Parallel()
	d := openDevice(t, t.TempDir(), identity(t), Options{})
	tests := []struct{ name, identity string }{
		{"empty", ""},
		{"not an email", "not an email"},
		{"github with no login", "github:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := d.Create(t.Context(), CreateOptions{Name: "x", Identity: tt.identity}); err == nil {
				t.Errorf("identity %q taken", tt.identity)
			}
		})
	}
	if d.InTeam() {
		t.Error("in a team after refusals")
	}
}

func TestControlRef_String_NamesWhereItRuns(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		ref  ControlRef
		want string
	}{
		{"embedded", ControlRef{Embedded: true}, "this daemon"},
		{"remote", ControlRef{Name: "control", Addr: "hub:control", Fingerprint: "fp"}, "control at hub:control"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.ref.String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestUntouched_TeamOfOne_OnlyUntilUsed(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	if !d.Untouched() {
		t.Fatal("a new team of one isn't untouched")
	}
	if err := d.SetPolicy(t.Context(), "grants: []\n"); err != nil {
		t.Fatal(err)
	}
	if d.Untouched() {
		t.Error("untouched after a policy change")
	}
	if openDevice(t, t.TempDir(), identity(t), Options{}).Untouched() {
		t.Error("a device in no team is untouched")
	}
}

func TestLeave_TeamOfOne_ForgetsTeamAndKey(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	key := d.KeyID()
	if err := d.Leave(); err != nil {
		t.Fatal(err)
	}
	if d.InTeam() || d.KeyID() == key {
		t.Error("still in the team, or the same key")
	}
	if _, err := os.Stat(filepath.Join(d.o.Dir, logFile)); !os.IsNotExist(err) {
		t.Errorf("log kept: %v", err)
	}
	if err := d.Create(t.Context(), CreateOptions{Name: "new", Identity: "olive@acme.dev"}); err != nil {
		t.Errorf("create after leave: %v", err)
	}
}

func TestCreate_InTeamOfOne_LeavesItOnlyIfUntouched(t *testing.T) {
	t.Parallel()
	d := soloDevice(t, nil)
	if err := d.Create(t.Context(), CreateOptions{Name: "acme", Identity: "a@acme.dev"}); err != nil {
		t.Fatalf("Create over an untouched team of one: %v", err)
	}
	if s, err := d.Summary(); err != nil || s.Name != "acme" {
		t.Fatalf("team after Create: %+v, %v", s, err)
	}
	if err := d.SetPolicy(t.Context(), "grants: []\n"); err != nil {
		t.Fatal(err)
	}
	if err := d.Create(t.Context(), CreateOptions{Name: "other", Identity: "a@acme.dev"}); !errors.Is(err, ErrInTeam) {
		t.Fatalf("Create over a used team = %v; want ErrInTeam", err)
	}
}
