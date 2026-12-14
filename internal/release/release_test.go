package release

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aead.dev/minisign"
)

const sum = "aa00000000000000000000000000000000000000000000000000000000000000"

func testManifest(v string) Manifest {
	return Manifest{Format: 1, Version: v, Proto: 1, Issued: time.Unix(0, 0).UTC(),
		Artifacts: map[string]Artifact{"linux-amd64": {URL: "displacer-" + v + "-linux-amd64", SHA256: sum}}}
}

func key(t *testing.T) (minisign.PublicKey, minisign.PrivateKey) {
	t.Helper()
	pub, priv, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv
}

func signed(t *testing.T, m Manifest, priv minisign.PrivateKey) ([]byte, []byte) {
	t.Helper()
	b, err := m.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b, minisign.Sign(priv, b)
}

func TestVerify_Cases_TrustOnlyGoodSignatures(t *testing.T) {
	t.Parallel()
	pub, priv := key(t)
	otherPub, otherPriv := key(t)
	body, sig := signed(t, testManifest("0.2.0"), priv)
	_, otherSig := signed(t, testManifest("0.2.0"), otherPriv)
	tampered := bytes.Replace(body, []byte("0.2.0"), []byte("0.3.0"), 1)

	tests := []struct {
		name      string
		body, sig []byte
		keys      []minisign.PublicKey
		want      error // nil: verified
	}{
		{"valid", body, sig, []minisign.PublicKey{pub}, nil},
		{"valid with a second trusted key", body, sig, []minisign.PublicKey{otherPub, pub}, nil},
		{"tampered manifest", tampered, sig, []minisign.PublicKey{pub}, ErrBadSignature},
		{"unknown key", body, otherSig, []minisign.PublicKey{pub}, ErrUnknownKey},
		{"no keys", body, sig, nil, ErrNoKeys},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := Verify(tt.body, tt.sig, tt.keys)
			if tt.want == nil {
				if err != nil || m.Version != "0.2.0" {
					t.Fatalf("Verify = %+v, %v; want 0.2.0", m, err)
				}
				return
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("Verify err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestVerify_SLHDSAKey_Verified(t *testing.T) {
	t.Parallel()
	pub, priv, err := minisign.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	body, sig := signed(t, testManifest("0.2.0"), priv)
	if _, err := Verify(body, sig, []minisign.PublicKey{pub}); err != nil {
		t.Fatal(err)
	}
}

func TestVerify_NewerFormat_Refused(t *testing.T) {
	t.Parallel()
	pub, priv := key(t)
	m := testManifest("0.2.0")
	m.Format = Format + 1
	body, sig := signed(t, m, priv)
	if _, err := Verify(body, sig, []minisign.PublicKey{pub}); err == nil || !strings.Contains(err.Error(), "format") {
		t.Fatalf("Verify err = %v, want a format refusal", err)
	}
}

func TestDecide_Cases_OnlyNewerCompatibleBuilds(t *testing.T) {
	t.Parallel()
	here := Here{Version: "0.2.0", Proto: 2, Platform: "linux-amd64"}
	tests := []struct {
		name   string
		mutate func(*Manifest, *Here)
		want   error // nil: install
	}{
		{"newer", func(*Manifest, *Here) {}, nil},
		{"newer from a dev build", func(_ *Manifest, h *Here) { h.Version = "0.2.1-dev.3+gabc" }, nil},
		{"same", func(m *Manifest, _ *Here) { m.Version = "0.2.0" }, ErrUpToDate},
		{"downgrade", func(m *Manifest, _ *Here) { m.Version = "0.1.9" }, ErrDowngrade},
		{"downgrade to the release before a dev build", func(m *Manifest, h *Here) { m.Version = "0.2.0"; h.Version = "0.2.1-dev.1" }, ErrDowngrade},
		{"rolled back before", func(_ *Manifest, h *Here) { h.Bad = []string{"0.3.0"} }, ErrRolledBack},
		{"a level above ours", func(m *Manifest, _ *Here) { m.Proto, m.MinProto = 3, 3 }, ErrProto},
		{"a level below ours", func(m *Manifest, _ *Here) { m.Proto, m.MinProto = 1, 0 }, ErrProto},
		{"a new level that still answers ours", func(m *Manifest, _ *Here) { m.Proto, m.MinProto = 3, 2 }, nil},
		{"no binary for this platform", func(_ *Manifest, h *Here) { h.Platform = "linux-arm64" }, ErrNoPlatform},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, h := testManifest("0.3.0"), here
			m.Proto = 2
			tt.mutate(&m, &h)
			a, err := Decide(m, h)
			if tt.want == nil {
				if err != nil || a.SHA256 != sum {
					t.Fatalf("Decide = %+v, %v; want the artifact", a, err)
				}
				return
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("Decide err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestChoose_Asks_RefusedOrAllowed(t *testing.T) {
	t.Parallel()
	here := Here{Version: "0.2.0", Proto: 1, Platform: "linux-amd64"}
	tests := []struct {
		name    string
		offered string
		ask     Ask
		want    error // nil: install
	}{
		{"whatever is newer", "0.3.0", Ask{}, nil},
		{"the version offered", "0.3.0", Ask{Version: "0.3.0"}, nil},
		{"the version offered, with a leading v", "0.3.0", Ask{Version: "v0.3.0"}, nil},
		{"a version not offered", "0.3.0", Ask{Version: "0.2.5"}, ErrNotOffered},
		{"a downgrade unasked", "0.1.0", Ask{}, ErrDowngrade},
		{"a downgrade allowed", "0.1.0", Ask{AllowDowngrade: true}, nil},
		{"a downgrade below the minimum", "0.1.0", Ask{AllowDowngrade: true, MinBuild: "0.1.5"}, ErrBelowMinBuild},
		{"newer, at the minimum", "0.3.0", Ask{MinBuild: "0.3.0"}, nil},
		{"newer, still below the minimum", "0.3.0", Ask{MinBuild: "0.4.0"}, ErrBelowMinBuild},
		{"the same, even when downgrades are allowed", "0.2.0", Ask{AllowDowngrade: true}, ErrUpToDate},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Choose(testManifest(tt.offered), here, tt.ask)
			if tt.want == nil && err != nil {
				t.Fatalf("Choose err = %v, want the artifact", err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("Choose err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestBuild_Files_HashedAndNamed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "displacer-0.2.0-linux-amd64")
	if err := os.WriteFile(path, []byte("hello"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := Build("v0.2.0", map[string]string{"linux-amd64": path}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	a := m.Artifacts["linux-amd64"]
	const want = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" // sha256("hello")
	if m.Version != "0.2.0" || a.SHA256 != want || a.Size != 5 || a.URL != "displacer-0.2.0-linux-amd64" {
		t.Fatalf("Build = %+v", m)
	}
	if lo, hi := m.Window(); lo != MinProto || hi != Proto {
		t.Fatalf("Window = %d-%d", lo, hi)
	}
}

func TestTrustedKeys_BadExtra_Error(t *testing.T) {
	t.Parallel()
	pub, _ := key(t)
	if keys, err := TrustedKeys([]string{pub.String()}); err != nil || len(keys) != 1 {
		t.Fatalf("TrustedKeys = %v, %v", keys, err)
	}
	if _, err := TrustedKeys([]string{"not a key"}); err == nil {
		t.Fatal("TrustedKeys took a bad key")
	}
}

func TestCheckFiles_Cases_MatchOrMismatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bin := filepath.Join(dir, "displacer-0.2.0-linux-amd64")
	if err := os.WriteFile(bin, []byte("hello"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(dir, "manifest.json")
	good, err := Build("0.2.0", map[string]string{"linux-amd64": bin}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := Build("0.2.0", map[string]string{"linux-amd64": bin}, "https://example.com/r", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	changed := testManifest("0.2.0")
	changed.Artifacts["linux-amd64"] = Artifact{URL: filepath.Base(bin), SHA256: sum, Size: 5}

	tests := []struct {
		name    string
		m       Manifest
		wantErr bool
	}{
		{"matching binary", good, false},
		{"absolute URL skipped", elsewhere, false},
		{"different sha256", changed, true},
		{"binary not there", testManifest("0.2.0"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := CheckFiles(tt.m, manifest); (err != nil) != tt.wantErr {
				t.Fatalf("CheckFiles = %v, want error %v", err, tt.wantErr)
			}
		})
	}
}

func TestKeyID_Number_SixteenUpperHexDigits(t *testing.T) {
	t.Parallel()
	if got := KeyID(0xabc); got != "0000000000000ABC" {
		t.Fatalf("KeyID = %q", got)
	}
}
