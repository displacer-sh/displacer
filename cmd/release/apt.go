package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/md5" //nolint:gosec // apt's index lists MD5 beside SHA256; nothing trusts it alone
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The apt repository's layout: one suite, one component, every package in
// one pool directory. Its sources line is
//
//	deb [signed-by=/etc/apt/keyrings/displacer.asc] https://apt.displacer.sh stable main
const (
	aptSuite     = "stable"
	aptComponent = "main"
	aptPool      = "pool/main/d/displacer"
)

// aptArchs are the architectures the repository indexes, whether or not a
// release has a package for each yet.
var aptArchs = []string{"amd64", "arm64"}

// aptRepo adds .deb packages to the repository checked out at -repo and
// rewrites its indices from everything in its pool, then signs them with
// the key at -key: InRelease, Release.gpg, and displacer.asc, the public
// key people add.
func aptRepo(args []string) error {
	fs := flag.NewFlagSet("apt", flag.ExitOnError)
	repo := fs.String("repo", "", "the apt repository's checkout")
	keyPath := fs.String("key", "", "the repository's signing key, armored (release apt-key makes one)")
	_ = fs.Parse(args)
	if *repo == "" || *keyPath == "" {
		return errors.New("want -repo and -key")
	}
	signer, err := loadSigner(*keyPath)
	if err != nil {
		return err
	}
	pool := filepath.Join(*repo, filepath.FromSlash(aptPool))
	if err := os.MkdirAll(pool, 0o755); err != nil {
		return err
	}
	for _, deb := range fs.Args() {
		if err := copyFile(deb, filepath.Join(pool, filepath.Base(deb))); err != nil {
			return err
		}
	}
	debs, err := filepath.Glob(filepath.Join(pool, "*.deb"))
	if err != nil {
		return err
	}
	sort.Strings(debs)
	byArch := map[string][]string{}
	for _, deb := range debs {
		stanza, arch, err := aptStanza(deb, path.Join(aptPool, filepath.Base(deb)))
		if err != nil {
			return fmt.Errorf("%s: %w", deb, err)
		}
		byArch[arch] = append(byArch[arch], stanza)
	}
	dists := filepath.Join(*repo, "dists", aptSuite)
	var indices []string
	for _, arch := range aptArchs {
		rel := path.Join(aptComponent, "binary-"+arch)
		dir := filepath.Join(dists, filepath.FromSlash(rel))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		body := []byte(strings.Join(byArch[arch], "\n"))
		if err := os.WriteFile(filepath.Join(dir, "Packages"), body, 0o644); err != nil {
			return err
		}
		var gz bytes.Buffer
		zw := gzip.NewWriter(&gz)
		_, _ = zw.Write(body)
		if err := zw.Close(); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "Packages.gz"), gz.Bytes(), 0o644); err != nil {
			return err
		}
		indices = append(indices, path.Join(rel, "Packages"), path.Join(rel, "Packages.gz"))
	}
	release, err := aptRelease(dists, indices, time.Now())
	if err != nil {
		return err
	}
	if err := signer.write(dists, release); err != nil {
		return err
	}
	if err := signer.writePublic(filepath.Join(*repo, "displacer.asc")); err != nil {
		return err
	}
	fmt.Printf("%s: %d packages indexed and signed\n", *repo, len(debs))
	return nil
}

// aptRelease is the suite's Release file: what it is and the hashes of its
// indices, relative to dists.
func aptRelease(dists string, indices []string, now time.Time) ([]byte, error) {
	var md5s, sha256s strings.Builder
	for _, rel := range indices {
		b, err := os.ReadFile(filepath.Join(dists, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		m, s := md5.Sum(b), sha256.Sum256(b) //nolint:gosec // see the import
		fmt.Fprintf(&md5s, " %s %d %s\n", hex.EncodeToString(m[:]), len(b), rel)
		fmt.Fprintf(&sha256s, " %s %d %s\n", hex.EncodeToString(s[:]), len(b), rel)
	}
	var r strings.Builder
	fmt.Fprintf(&r, "Origin: displacer\nLabel: displacer\nSuite: %s\nCodename: %s\n", aptSuite, aptSuite)
	fmt.Fprintf(&r, "Date: %s\n", now.UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&r, "Architectures: %s\nComponents: %s\n", strings.Join(aptArchs, " "), aptComponent)
	r.WriteString("Description: displacer's packages\n")
	r.WriteString("MD5Sum:\n" + md5s.String())
	r.WriteString("SHA256:\n" + sha256s.String())
	return []byte(r.String()), nil
}

// aptStanza is a package's entry in Packages: its control file, then where
// it is and its hashes. It also returns the package's architecture.
func aptStanza(deb, filename string) (string, string, error) {
	b, err := os.ReadFile(deb)
	if err != nil {
		return "", "", err
	}
	control, err := debControl(b)
	if err != nil {
		return "", "", err
	}
	arch := controlField(control, "Architecture")
	if arch == "" {
		return "", "", errors.New("its control file names no Architecture")
	}
	m, s := md5.Sum(b), sha256.Sum256(b) //nolint:gosec // see the import
	stanza := strings.TrimRight(control, "\n") + "\n" +
		fmt.Sprintf("Filename: %s\nSize: %d\nMD5sum: %s\nSHA256: %s\n", filename, len(b),
			hex.EncodeToString(m[:]), hex.EncodeToString(s[:]))
	return stanza, arch, nil
}

func controlField(control, name string) string {
	sc := bufio.NewScanner(strings.NewReader(control))
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), ":"); ok && k == name {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// debControl reads the control file out of a .deb: an ar archive whose
// control.tar.gz holds ./control.
func debControl(deb []byte) (string, error) {
	const magic = "!<arch>\n"
	if !bytes.HasPrefix(deb, []byte(magic)) {
		return "", errors.New("not a .deb (no ar header)")
	}
	rest := deb[len(magic):]
	for len(rest) >= 60 {
		hdr := rest[:60]
		name := strings.TrimRight(strings.TrimSpace(string(hdr[:16])), "/")
		var size int
		if _, err := fmt.Sscanf(strings.TrimSpace(string(hdr[48:58])), "%d", &size); err != nil {
			return "", fmt.Errorf("member %q: bad size", name)
		}
		if len(rest) < 60+size {
			return "", fmt.Errorf("member %q is cut short", name)
		}
		body := rest[60 : 60+size]
		if name == "control.tar.gz" {
			return tarControl(body)
		}
		if strings.HasPrefix(name, "control.tar") {
			return "", fmt.Errorf("%s: only gzip control archives are read (nfpm's default)", name)
		}
		rest = rest[60+size+size%2:]
	}
	return "", errors.New("no control.tar.gz in it")
}

func tarControl(gz []byte) (string, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return "", err
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			return "", fmt.Errorf("no control file: %w", err)
		}
		if path.Clean(strings.TrimPrefix(h.Name, "./")) == "control" {
			b, err := io.ReadAll(io.LimitReader(tr, 1<<20))
			return string(b), err
		}
	}
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}
