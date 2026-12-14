package provision

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"
)

// verifyHarness is the rendered install script's verify function on its
// own, run as `sh harness FILE SIG`.
func verifyHarness(t *testing.T, keys []ReleaseKey) string {
	t.Helper()
	o := testOptions(t)
	o.Keys = keys
	script, err := render("install.sh", struct {
		Options
		Credential string
	}{Options: o})
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(script, "verify() {")
	end := strings.Index(script[start:], "\n}\n")
	if start < 0 || end < 0 {
		t.Fatal("no verify function in the install script")
	}
	harness := "set -eu\nsay() { echo \"$*\" >&2; }\ndie() { say \"$*\"; exit 1; }\nwork=$(mktemp -d)\ntrap 'rm -rf \"$work\"' EXIT\n" +
		script[start:start+end+3] + "verify \"$1\" \"$2\"\n"
	path := filepath.Join(t.TempDir(), "verify.sh")
	if err := os.WriteFile(path, []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// opensslHas reports whether the openssl on PATH is 3.x or newer, and
// whether it has SLH-DSA (3.5 or newer).
func opensslHas() (ed25519, slhdsa bool) {
	v, err := exec.Command("openssl", "version").Output()
	if err != nil || !bytes.HasPrefix(v, []byte("OpenSSL ")) || bytes.HasPrefix(v, []byte("OpenSSL 1.")) {
		return false, false
	}
	algs, _ := exec.Command("openssl", "list", "-signature-algorithms").Output()
	return true, bytes.Contains(bytes.ToLower(algs), []byte("slh-dsa"))
}

// The script's check agrees with minisign's on good, tampered and foreign
// signatures, for Ed25519 and SLH-DSA keys. It runs only where openssl can
// check them, as it must on the server.
func TestInstallScript_Verify_AgreesWithMinisign(t *testing.T) {
	t.Parallel()
	haveEd, haveSLH := opensslHas()
	if !haveEd {
		t.Skip("no OpenSSL 3 on PATH")
	}
	edPub, edPriv, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	slhPub, slhPriv, err := minisign.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, strangerPriv, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	var keys []ReleaseKey
	for _, k := range []minisign.PublicKey{edPub, slhPub} {
		rk, err := NewReleaseKey(k)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, rk)
	}
	harness := verifyHarness(t, keys)
	body := []byte(`{"format": 1, "version": "0.2.0"}` + "\n")
	slhSig := minisign.SignWithComments(slhPriv, body, "displacer 0.2.0", "")
	tests := []struct {
		name     string
		slh      bool
		file     []byte
		sig      []byte
		verified bool
	}{
		{"Ed25519", false, body, minisign.Sign(edPriv, body), true},
		{"Ed25519, tampered file", false, append(bytes.Clone(body), ' '), minisign.Sign(edPriv, body), false},
		{"a key it doesn't trust", false, body, minisign.Sign(strangerPriv, body), false},
		{"SLH-DSA", true, body, slhSig, true},
		{"SLH-DSA, tampered file", true, append(bytes.Clone(body), ' '), slhSig, false},
		{"SLH-DSA, tampered trusted comment", true, body, bytes.Replace(slhSig, []byte("0.2.0"), []byte("0.3.0"), 1), false},
		{"not a signature", false, body, []byte("hello\n"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if tt.slh && !haveSLH {
				t.Skip("openssl on PATH has no SLH-DSA (3.5 or newer does)")
			}
			dir := t.TempDir()
			file, sig := filepath.Join(dir, "manifest.json"), filepath.Join(dir, "manifest.json.minisig")
			if err := os.WriteFile(file, tt.file, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(sig, tt.sig, 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("sh", harness, file, sig).CombinedOutput()
			if (err == nil) != tt.verified {
				t.Errorf("verified = %v, want %v: %s", err == nil, tt.verified, out)
			}
		})
	}
}
