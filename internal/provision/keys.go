package provision

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"

	"aead.dev/minisign"
)

// DER prefixes of a SubjectPublicKeyInfo for each kind of minisign key:
// what openssl reads the raw 32-byte public key as. spkiSLHDSA is for
// SLH-DSA-SHA2-128s, OID 2.16.840.1.101.3.4.3.20.
var (
	spkiEd25519 = []byte{0x30, 0x2a, 0x30, 0x05, 0x06, 0x03, 0x2b, 0x65, 0x70, 0x03, 0x21, 0x00}
	spkiSLHDSA  = []byte{0x30, 0x30, 0x30, 0x0b, 0x06, 0x09, 0x60, 0x86, 0x48, 0x01, 0x65, 0x03, 0x04, 0x03, 0x14,
		0x03, 0x21, 0x00}
)

// ReleaseKey is a minisign release key as the setup script checks a
// signature with it. openssl verifies it (Ed25519 with OpenSSL 3, SLH-DSA
// with 3.5 or newer), so no minisign binary has to be fetched and
// trusted first.
type ReleaseKey struct {
	// Line is the key as a .pub file's second line and DISPLACER_UPDATE_KEYS
	// write it.
	Line string
	// ID is the key ID's 8 bytes in hex, in the order a signature carries
	// them, so the script compares them as they come.
	ID string
	// SPKI is the key as base64 DER, the body of a PEM public key.
	SPKI string
}

// NewReleaseKey reads k for the script. It refuses a key type openssl
// can't check on a new server.
//
// A minisign public key is 42 bytes: a 2-byte algorithm, the 8-byte key
// ID and the 32-byte key. The SPKI is the algorithm's DER prefix followed
// by the 32-byte key.
func NewReleaseKey(k minisign.PublicKey) (ReleaseKey, error) {
	var prefix []byte
	switch k.Algorithm() {
	case minisign.EdDSA:
		prefix = spkiEd25519
	case minisign.SLHDSA:
		prefix = spkiSLHDSA
	default:
		return ReleaseKey{}, fmt.Errorf("release key %016X: a key type a new server can't check", k.ID())
	}
	raw, err := base64.StdEncoding.DecodeString(k.String())
	if err != nil || len(raw) != 42 {
		return ReleaseKey{}, errors.New("release key: not a minisign public key")
	}
	der := append(append([]byte{}, prefix...), raw[10:]...)
	return ReleaseKey{Line: k.String(), ID: hex.EncodeToString(raw[2:10]), SPKI: base64.StdEncoding.EncodeToString(der)}, nil
}
