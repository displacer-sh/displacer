package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
)

// fakeDeb is a .deb as nfpm writes one, with only its control file.
func fakeDeb(t *testing.T, arch string) []byte {
	t.Helper()
	control := fmt.Sprintf("Package: displacer\nVersion: 1.2.3\nArchitecture: %s\nMaintainer: x\nDescription: d\n", arch)
	var tgz bytes.Buffer
	zw := gzip.NewWriter(&tgz)
	tw := tar.NewWriter(zw)
	if err := tw.WriteHeader(&tar.Header{Name: "./control", Mode: 0o644, Size: int64(len(control))}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte(control))
	_ = tw.Close()
	_ = zw.Close()
	var deb bytes.Buffer
	deb.WriteString("!<arch>\n")
	member := func(name string, body []byte) {
		fmt.Fprintf(&deb, "%-16s%-12s%-6s%-6s%-8s%-10d`\n", name, "0", "0", "0", "100644", len(body))
		deb.Write(body)
		if len(body)%2 == 1 {
			deb.WriteByte('\n')
		}
	}
	member("debian-binary", []byte("2.0\n"))
	member("control.tar.gz", tgz.Bytes())
	member("data.tar.gz", nil)
	return deb.Bytes()
}

func TestAptRepo_TwoArchs_IndexedAndSigned(t *testing.T) {
	t.Setenv(passphraseEnv, "correct horse")
	dir := t.TempDir()
	key := filepath.Join(dir, "apt.asc")
	if err := aptKey([]string{"-out", key}); err != nil {
		t.Fatal(err)
	}
	if err := aptKey([]string{"-out", key}); err == nil {
		t.Fatal("apt-key overwrote a key")
	}
	var debs []string
	for _, arch := range []string{"amd64", "arm64"} {
		p := filepath.Join(dir, "displacer_1.2.3_"+arch+".deb")
		if err := os.WriteFile(p, fakeDeb(t, arch), 0o644); err != nil {
			t.Fatal(err)
		}
		debs = append(debs, p)
	}
	repo := filepath.Join(dir, "repo")
	if err := aptRepo(append([]string{"-repo", repo, "-key", key}, debs...)); err != nil {
		t.Fatal(err)
	}

	pkgs, err := os.ReadFile(filepath.Join(repo, "dists/stable/main/binary-arm64/Packages"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Architecture: arm64", "Filename: pool/main/d/displacer/displacer_1.2.3_arm64.deb", "SHA256: "} {
		if !strings.Contains(string(pkgs), want) {
			t.Errorf("Packages lacks %q:\n%s", want, pkgs)
		}
	}
	if strings.Contains(string(pkgs), "amd64") {
		t.Errorf("arm64's Packages lists amd64:\n%s", pkgs)
	}

	pub, err := os.Open(filepath.Join(repo, "displacer.asc"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pub.Close() }()
	ring, err := openpgp.ReadArmoredKeyRing(pub)
	if err != nil {
		t.Fatal(err)
	}
	if ring[0].PrivateKey != nil {
		t.Fatal("displacer.asc carries the private key")
	}
	in, err := os.ReadFile(filepath.Join(repo, "dists/stable/InRelease"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := clearsign.Decode(in)
	if b == nil {
		t.Fatal("InRelease isn't clearsigned")
	}
	if _, err := b.VerifySignature(ring, nil); err != nil {
		t.Fatalf("InRelease: %v", err)
	}
	if !strings.Contains(string(b.Plaintext), "main/binary-amd64/Packages.gz") {
		t.Errorf("Release doesn't list the indices:\n%s", b.Plaintext)
	}
	rel, _ := os.ReadFile(filepath.Join(repo, "dists/stable/Release"))
	sig, _ := os.Open(filepath.Join(repo, "dists/stable/Release.gpg"))
	defer func() { _ = sig.Close() }()
	if _, err := openpgp.CheckArmoredDetachedSignature(ring, bytes.NewReader(rel), sig, nil); err != nil {
		t.Fatalf("Release.gpg: %v", err)
	}
}

func TestBrew_Release_WritesFormulaAndCask(t *testing.T) {
	dist, out := t.TempDir(), t.TempDir()
	for _, p := range []string{"darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64"} {
		if err := os.WriteFile(filepath.Join(dist, "displacer-1.2.3-"+p), []byte(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dist, "Displacer-1.2.3.zip"), []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := brew([]string{"-version", "1.2.3", "-url", "https://dl.example/v1.2.3/", "-dist", dist, "-out", out}); err != nil {
		t.Fatal(err)
	}
	f, _ := os.ReadFile(filepath.Join(out, "Formula/displacer.rb"))
	c, _ := os.ReadFile(filepath.Join(out, "Casks/displacer.rb"))
	for _, want := range []string{`url "https://dl.example/v1.2.3/displacer-1.2.3-linux-arm64"`, `managed-by`, `conflicts_with cask: "displacer"`} {
		if !strings.Contains(string(f), want) {
			t.Errorf("formula lacks %q", want)
		}
	}
	for _, want := range []string{`url "https://dl.example/v1.2.3/Displacer-1.2.3.zip"`, "auto_updates true", `binary "#{appdir}/Displacer.app/Contents/Helpers/displacer"`} {
		if !strings.Contains(string(c), want) {
			t.Errorf("cask lacks %q", want)
		}
	}
	if err := brew([]string{"-version", "1.2.3-dev.1", "-url", "u", "-dist", dist, "-out", out}); err == nil {
		t.Error("brew took a dev version")
	}
}
