package trust

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestBuildAtLeast_Builds_ComparedAsSemver(t *testing.T) {
	t.Parallel()
	cases := []struct {
		build, minimum string
		want           bool
	}{
		{"", "", true},
		{"dev", "", true},
		{"1.4.2", "1.4.2", true},
		{"v1.4.2", "1.4.2", true},
		{"1.10.0", "1.9.0", true},
		{"2.0.0", "1.9.9", true},
		{"1.4.2+meta", "1.4.2", true},
		{"1.4.1", "1.4.2", false},
		{"1.4.2-rc.1", "1.4.2", false},
		{"1.4.2-rc.2", "1.4.2-rc.1", true},
		{"v1.4.2-3-gabcdef0", "1.4.2", false}, // git describe past a tag: a pre-release
		{"v1.4.2-3-gabcdef0", "1.4.1", true},
		{"dev", "0.0.1", false},
		{"", "0.0.1", false},
		{"a009639", "0.0.1", false},
		{"a009639-dirty", "0.0.1", false},
		{"1234567", "0.0.1", false}, // a commit hash of digits only
		{"1.4", "1.0.0", false},
		{"1.4.2", "not-a-version", false},
	}
	for _, c := range cases {
		if got := BuildAtLeast(c.build, c.minimum); got != c.want {
			t.Errorf("BuildAtLeast(%q, %q) = %v, want %v", c.build, c.minimum, got, c.want)
		}
	}
}

func TestValidRelease_Versions_OnlyFullReleases(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"1.4.2": true, "0.0.1": true, "1.5.0-rc.1": true,
		"v1.4.2": false, "1.4": false, "1": false, "1.4.2+meta": false, "dev": false, "": false, "01.2.3": false,
	}
	for v, want := range cases {
		if got := ValidRelease(v); got != want {
			t.Errorf("ValidRelease(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestApplyMinBuild_Signers_OnlyAdminsChangeIt(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		signer func(f *fixture) Key
		build  string
		want   error
	}{
		{"admin sets", func(f *fixture) Key { return f.admin }, "1.4.2", nil},
		{"root sets", func(f *fixture) Key { return f.root }, "1.5.0-rc.1", nil},
		{"admin clears", func(f *fixture) Key { return f.admin }, "", nil},
		{"member's device", func(f *fixture) Key { return f.memDev }, "1.4.2", ErrNotAllowed},
		{"owner's device without admin key", func(f *fixture) Key { return f.ownerDev }, "1.4.2", ErrNotAllowed},
		{"not a release", func(f *fixture) Key { return f.admin }, "v1.4.2", ErrInvalid},
		{"commit", func(f *fixture) Key { return f.admin }, "a009639", ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			f.apply(f.admin, KindMinBuild, MinBuildBody{Build: "0.9.0"})
			err := f.try(c.signer(f), KindMinBuild, MinBuildBody{Build: c.build})
			if !errors.Is(err, c.want) {
				t.Fatalf("Apply = %v, want %v", err, c.want)
			}
			want := c.build
			if c.want != nil {
				want = "0.9.0"
			}
			if got := f.s.MinBuild(); got != want {
				t.Errorf("MinBuild = %q, want %q", got, want)
			}
			if got := f.s.Clone().MinBuild(); got != want {
				t.Errorf("Clone().MinBuild = %q, want %q", got, want)
			}
		})
	}
}

func TestBuildBelowError_Message_NamesVersions(t *testing.T) {
	t.Parallel()
	msg := BuildBelowError("machine box", "1.3.0", "1.4.2").Error()
	for _, want := range []string{"machine box", "1.3.0", "1.4.2 or newer", "update displacer"} {
		if !strings.Contains(msg, want) {
			t.Errorf("%q lacks %q", msg, want)
		}
	}
}

// certWithExt issues a certificate for the member's device carrying ext,
// signed over it.
func (f *fixture) certWithExt(ext string) Cert {
	f.t.Helper()
	head, _ := f.s.Head()
	c, err := IssueCert(f.ctl, "team-1", f.memDevID, false, fp("mem-dev"), head, f.now.Add(10*time.Minute))
	if err != nil {
		f.t.Fatal(err)
	}
	c.Ext = json.RawMessage(ext)
	c.Sig = f.ctl.Sign(c.signingBytes())
	return c
}

// TestVerifyCert_Extensions_AcceptedOnlyIfUnderstood sends each
// certificate through JSON first, as it would travel, to check Ext comes
// back byte for byte.
func TestVerifyCert_Extensions_AcceptedOnlyIfUnderstood(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		ext  string
		want error // nil: accepted
	}{
		{"none", "", nil},
		{"optional only", `{"optional":{"region":"eu"}}`, nil},
		{"must-understand", `{"scope":"read-only"}`, ErrUpdate},
		{"must-understand beside optional", `{"optional":{},"scope":"x"}`, ErrUpdate},
		{"optional not an object", `{"optional":"x"}`, ErrCert},
		{"not an object", `[1]`, ErrCert},
		{"not compact", `{ "optional":{}}`, ErrCert},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			cert := f.certWithExt(c.ext)
			raw, err := json.Marshal(cert)
			if err != nil {
				t.Fatal(err)
			}
			var got Cert
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			_, err = f.s.VerifyCert(got, fp("mem-dev"), f.now)
			if c.want == nil && err != nil {
				t.Fatalf("VerifyCert = %v", err)
			}
			if c.want != nil && (!errors.Is(err, c.want) || !errors.Is(err, ErrCert)) {
				t.Fatalf("VerifyCert = %v, want %v", err, c.want)
			}
		})
	}
}

func TestVerifyCert_ExtensionAddedAfterSigning_BadSignature(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	c := f.certWithExt("")
	c.Ext = json.RawMessage(`{"optional":{"x":1}}`)
	if _, err := f.s.VerifyCert(c, fp("mem-dev"), f.now); err == nil || !strings.Contains(err.Error(), "bad signature") {
		t.Fatalf("VerifyCert = %v, want a bad signature", err)
	}
	c = f.certWithExt(`{"scope":"x"}`)
	c.Ext = nil
	if _, err := f.s.VerifyCert(c, fp("mem-dev"), f.now); err == nil || !strings.Contains(err.Error(), "bad signature") {
		t.Fatalf("VerifyCert with its extension dropped = %v, want a bad signature", err)
	}
}
