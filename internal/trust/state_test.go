package trust

import "testing"

func TestTLSInUse_Fingerprints_Expected(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.admin, KindDeviceRevoke, DeviceRevokeBody{ID: f.memDevID})
	cases := map[string]bool{
		fp("owner-dev"): true,
		fp("mem-dev"):   true,
		fp("devbox"):    true,
		fp("unused"):    false,
	}
	for in, want := range cases {
		if got := f.s.TLSInUse(in); got != want {
			t.Errorf("TLSInUse(%s) = %v, want %v", in, got, want)
		}
	}
}

func TestRecipientKey_Keys_OnlyDevicesMachinesAndAdmins(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.apply(f.admin, KindDeviceRevoke, DeviceRevokeBody{ID: f.memDevID})
	cases := []struct {
		name string
		key  Key
		want bool
	}{
		{"current device", f.ownerDev, true},
		{"machine", f.mach, true},
		{"admin", f.admin, true},
		{"revoked device", f.memDev, false},
		{"root", f.root, false},
		{"control", f.ctl, false},
	}
	for _, c := range cases {
		if _, ok := f.s.RecipientKey(c.key.ID()); ok != c.want {
			t.Errorf("RecipientKey(%s) = %v, want %v", c.name, ok, c.want)
		}
	}
}

func TestValidNames_Inputs_Expected(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		check func(string) bool
		in    string
		want  bool
	}{
		{"machine", ValidMachineName, "devbox", true},
		{"machine with caps", ValidMachineName, "Devbox-2", true},
		{"machine starting with a dot", ValidMachineName, ".devbox", false},
		{"machine empty", ValidMachineName, "", false},
		{"env", ValidEnvName, "dev", true},
		{"env with caps", ValidEnvName, "Dev", false},
		{"tag", ValidTag, "env:dev", true},
		{"tag with a space", ValidTag, "env dev", false},
		{"tls", ValidTLS, fp("x"), true},
		{"tls uppercase", ValidTLS, "AB" + fp("x")[2:], false},
		{"id", ValidID, "0123456789abcdef0123456789abcdef", true},
		{"id too short", ValidID, "0123", false},
		{"role", ValidRole, RoleViewer, true},
		{"role unknown", ValidRole, "god", false},
	}
	for _, c := range cases {
		if got := c.check(c.in); got != c.want {
			t.Errorf("%s: %q = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestNewID_Twice_ValidAndDistinct(t *testing.T) {
	t.Parallel()
	a, b := mustID(t), mustID(t)
	if !ValidID(a) || !ValidID(b) || a == b {
		t.Fatalf("NewID gave %q and %q", a, b)
	}
}
