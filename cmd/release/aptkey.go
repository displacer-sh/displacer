package main

import (
	"bytes"
	"crypto"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/clearsign"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"golang.org/x/term"
)

// passphraseEnv may hold the apt key's passphrase, for a run with no
// terminal. Otherwise it's asked for.
const passphraseEnv = "APT_KEY_PASSPHRASE"

var pgpConfig = &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, DefaultHash: crypto.SHA256}

// aptKey makes the apt repository's signing key: an Ed25519 OpenPGP key,
// its private half encrypted with a passphrase asked for twice. It refuses
// to overwrite a key. Keep it offline, like the release key.
func aptKey(args []string) error {
	fs := flag.NewFlagSet("apt-key", flag.ExitOnError)
	out := fs.String("out", "", "where to write the armored private key")
	_ = fs.Parse(args)
	if *out == "" {
		return errors.New("want -out")
	}
	if _, err := os.Stat(*out); err == nil {
		return fmt.Errorf("%s exists: this never overwrites a key", *out)
	}
	pass, err := passphrase(true)
	if err != nil {
		return err
	}
	e, err := openpgp.NewEntity("displacer apt repository", "", "packages@displacer.sh", pgpConfig)
	if err != nil {
		return err
	}
	if err := e.EncryptPrivateKeys(pass, pgpConfig); err != nil {
		return err
	}
	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.PrivateKeyType, nil)
	if err != nil {
		return err
	}
	if err := e.SerializePrivateWithoutSigning(w, pgpConfig); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(*out, b.Bytes(), 0o600); err != nil {
		return err
	}
	fmt.Printf("wrote %s, key %X. Keep it offline and back it up.\n", *out, e.PrimaryKey.Fingerprint)
	return nil
}

// signer signs the repository's Release file.
type signer struct{ e *openpgp.Entity }

// loadSigner reads the armored key at path and decrypts it.
func loadSigner(path string) (*signer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	ring, err := openpgp.ReadArmoredKeyRing(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(ring) != 1 || ring[0].PrivateKey == nil {
		return nil, fmt.Errorf("%s: want one private key", path)
	}
	e := ring[0]
	if e.PrivateKey.Encrypted {
		pass, err := passphrase(false)
		if err != nil {
			return nil, err
		}
		if err := e.DecryptPrivateKeys(pass); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return &signer{e: e}, nil
}

// write signs release as dists/InRelease (inline) and Release.gpg
// (detached), beside Release itself.
func (s *signer) write(dists string, release []byte) error {
	if err := os.WriteFile(filepath.Join(dists, "Release"), release, 0o644); err != nil {
		return err
	}
	var in bytes.Buffer
	w, err := clearsign.Encode(&in, s.e.PrivateKey, pgpConfig)
	if err != nil {
		return err
	}
	if _, err := w.Write(release); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dists, "InRelease"), in.Bytes(), 0o644); err != nil {
		return err
	}
	var det bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&det, s.e, bytes.NewReader(release), pgpConfig); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dists, "Release.gpg"), det.Bytes(), 0o644)
}

// writePublic writes the public key, armored, for people to add to apt.
func (s *signer) writePublic(path string) error {
	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.PublicKeyType, nil)
	if err != nil {
		return err
	}
	if err := s.e.Serialize(w); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, append(b.Bytes(), '\n'), 0o644)
}

// passphrase is $APT_KEY_PASSPHRASE, or asked for on the terminal (twice
// when confirm is set).
func passphrase(confirm bool) ([]byte, error) {
	if p := os.Getenv(passphraseEnv); p != "" {
		return []byte(p), nil
	}
	fd := int(os.Stdin.Fd()) //nolint:gosec // a file descriptor fits an int
	if !term.IsTerminal(fd) {
		return nil, fmt.Errorf("no terminal to ask for the key's passphrase: set %s", passphraseEnv)
	}
	fmt.Fprint(os.Stderr, "apt key passphrase: ")
	p, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, err
	}
	if len(p) == 0 {
		return nil, errors.New("an empty passphrase")
	}
	if confirm {
		fmt.Fprint(os.Stderr, "again: ")
		again, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(p, again) {
			return nil, errors.New("the passphrases differ")
		}
	}
	return p, nil
}
