package tunnel

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadOrCreateIdentity_KeyWriteFails_NextStartWorks makes writing
// key.pem fail on first start. The next start must make an identity, not
// find a cert.pem whose key is missing and fail on every start after.
func TestLoadOrCreateIdentity_KeyWriteFails_NextStartWorks(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "key.pem")
	if err := os.Mkdir(keyPath, 0o700); err != nil { // a directory can't be written as a file
		t.Fatal(err)
	}
	if _, err := LoadOrCreateIdentity(dir); err == nil {
		t.Fatal("LoadOrCreateIdentity wrote key.pem over a directory")
	}
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateIdentity(dir); err != nil {
		t.Fatalf("the next start: %v", err)
	}
}

// TestLoadOrCreateIdentity_CertWithoutKey_MakesNewIdentity starts with
// the cert.pem an earlier build left when writing key.pem failed. With no
// key the certificate is no identity, so a new one is made.
func TestLoadOrCreateIdentity_CertWithoutKey_MakesNewIdentity(t *testing.T) {
	dir := t.TempDir()
	first, err := LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "key.pem")); err != nil {
		t.Fatal(err)
	}
	id, err := LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatalf("cert.pem without key.pem: %v", err)
	}
	if id.Fingerprint == first.Fingerprint {
		t.Fatal("kept a certificate whose key is gone")
	}
	again, err := LoadOrCreateIdentity(dir)
	if err != nil || again.Fingerprint != id.Fingerprint {
		t.Fatalf("the identity didn't stay: %v", err)
	}
}
