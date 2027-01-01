// Command release writes and checks a release's manifest for `make release`,
// and what the package managers read: the Homebrew tap's formula and cask,
// and the apt repository's signed indices. The manifest's signature is the
// minisign command's, with the owner's key, which stays offline. The apt
// repository's key is an OpenPGP key this command makes and asks the
// passphrase of, kept offline too.
//
//	go run ./cmd/release manifest -version 0.2.0 -out dist/0.2.0/manifest.json linux-amd64=dist/0.2.0/displacer-0.2.0-linux-amd64 ...
//	go run ./cmd/release verify -keys RWQ...,RWQ... dist/0.2.0/manifest.json
//	go run ./cmd/release notary-wait -key AuthKey.p8 -key-id ID -issuer UUID dist/notary-0.2.0.txt
//	go run ./cmd/release brew -version 0.2.0 -url URL -dist dist/0.2.0 -out dist/0.2.0/homebrew
//	go run ./cmd/release apt-key -out ~/keys/displacer-apt.asc
//	go run ./cmd/release apt -repo ~/displacer-apt -key ~/keys/displacer-apt.asc dist/0.2.0/*.deb
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"displacer.sh/displacer/internal/release"
	"displacer.sh/displacer/internal/version"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: release manifest|verify|check-version|notary-wait|brew|apt-key|apt ...")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "manifest":
		err = manifest(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	case "check-version":
		err = checkVersion(os.Args[2:])
	case "notary-wait":
		err = notaryWait(os.Args[2:])
	case "brew":
		err = brew(os.Args[2:])
	case "apt-key":
		err = aptKey(os.Args[2:])
	case "apt":
		err = aptRepo(os.Args[2:])
	default:
		err = fmt.Errorf("unknown command %q: want manifest, verify, check-version, notary-wait, brew, apt-key or apt", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

// manifest writes the manifest for PLATFORM=PATH binaries.
func manifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ExitOnError)
	ver := fs.String("version", "", "the release's version (semver)")
	out := fs.String("out", "", "where to write the manifest")
	base := fs.String("base-url", "", "URL the binaries are published under; empty: next to the manifest")
	notes := fs.String("notes", "", "the directory of each minor's notes (releases/0.4.md); empty: none")
	appcast := fs.String("appcast", "", "the Mac app's Sparkle feed, relative to the manifest or absolute; empty: none")
	_ = fs.Parse(args)
	files := map[string]string{}
	for _, a := range fs.Args() {
		platform, path, ok := strings.Cut(a, "=")
		if !ok {
			return fmt.Errorf("%q: want PLATFORM=PATH", a)
		}
		files[platform] = path
	}
	m, err := release.Build(*ver, files, *base, time.Now())
	if err != nil {
		return err
	}
	if *notes != "" {
		if m.Notes, err = release.LoadNotes(*notes, m.Version); err != nil {
			return err
		}
	}
	m.Appcast = *appcast
	b, err := m.Marshal()
	if err != nil {
		return err
	}
	return os.WriteFile(*out, b, 0o644)
}

// verify checks a signed manifest against keys, as an agent would, and
// that every binary it names next to it matches its sha256.
func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	keyList := fs.String("keys", "", "the trusted public keys, comma separated")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("want the manifest's path")
	}
	path := fs.Arg(0)
	keys, err := release.ParseKeys(*keyList)
	if err != nil {
		return err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	sig, err := os.ReadFile(path + ".minisig")
	if err != nil {
		return err
	}
	m, err := release.Verify(body, sig, keys)
	if err != nil {
		return err
	}
	if err := release.CheckFiles(m, path); err != nil {
		return err
	}
	lo, hi := m.Window()
	fmt.Printf("%s verified: version %s, protocol %d to %d, %d binaries\n", path, m.Version, lo, hi, len(m.Artifacts))
	return nil
}

// checkVersion refuses to release anything but X.Y.Z, or a pre-release
// with -allow-prerelease (a beta channel).
func checkVersion(args []string) error {
	fs := flag.NewFlagSet("check-version", flag.ExitOnError)
	pre := fs.Bool("allow-prerelease", false, "allow a pre-release such as 0.2.0-rc.1")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("want the version")
	}
	v := fs.Arg(0)
	switch {
	case !version.Valid(v):
		return fmt.Errorf("%q isn't semver", v)
	case version.IsRelease(v):
		return nil
	case !*pre:
		return fmt.Errorf("%s isn't a release: check out a tag vX.Y.Z, or set PRERELEASE=1", v)
	case strings.Contains(v, "+"):
		return fmt.Errorf("%s has build metadata: tag the commit (v0.2.0-rc.1) first", v)
	}
	return nil
}
