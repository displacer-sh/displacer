package trust

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
)

// Key is one actor's private key pair: Ed25519 for signing and X25519 for
// receiving sealed data. Its zero value is not usable; make one with NewKey
// or LoadOrCreateKey. String and GoString print the public ID only.
type Key struct {
	sign ed25519.PrivateKey
	box  *ecdh.PrivateKey
}

// PublicKey is the public half of a Key. Sign verifies the key's
// signatures, and Box is the 32-byte X25519 public key that sealed data is
// encrypted to.
type PublicKey struct {
	Sign ed25519.PublicKey `json:"sign"`
	Box  []byte            `json:"box"`
}

// NewKey makes a fresh key pair from crypto/rand. Most callers want
// [LoadOrCreateKey], which keeps the key on disk.
func NewKey() (Key, error) {
	_, sign, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Key{}, fmt.Errorf("trust: make signing key: %w", err)
	}
	box, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return Key{}, fmt.Errorf("trust: make box key: %w", err)
	}
	return Key{sign: sign, box: box}, nil
}

// keyFromBytes rebuilds a Key from an Ed25519 seed and an X25519 private key.
func keyFromBytes(seed, box []byte) (Key, error) {
	if len(seed) != ed25519.SeedSize {
		return Key{}, errors.New("trust: signing key has the wrong length")
	}
	b, err := ecdh.X25519().NewPrivateKey(box)
	if err != nil {
		return Key{}, errors.New("trust: box key is not a valid X25519 key")
	}
	return Key{sign: ed25519.NewKeyFromSeed(seed), box: b}, nil
}

// Valid reports whether k holds a key pair.
func (k Key) Valid() bool { return k.sign != nil && k.box != nil }

// Public is k's public half.
func (k Key) Public() PublicKey {
	if !k.Valid() {
		return PublicKey{}
	}
	return PublicKey{
		Sign: append(ed25519.PublicKey(nil), k.sign.Public().(ed25519.PublicKey)...),
		Box:  k.box.PublicKey().Bytes(),
	}
}

// ID is the ID of k's public half.
func (k Key) ID() string { return k.Public().ID() }

// Sign signs msg with k's Ed25519 key, or returns nil if k isn't
// [Key.Valid]. Records and certificates sign their own domain-separated
// encodings, each starting with a fixed label. A caller signing anything
// else must make sure its message can't be mistaken for one of those.
func (k Key) Sign(msg []byte) []byte {
	if !k.Valid() {
		return nil
	}
	return ed25519.Sign(k.sign, msg)
}

// BoxPrivate returns a copy of k's X25519 private key bytes. It exists to
// be passed straight to the sealed package to open envelopes addressed to
// k. Nothing else should use it, and the bytes must never be logged,
// stored elsewhere or sent.
func (k Key) BoxPrivate() []byte {
	if !k.Valid() {
		return nil
	}
	return k.box.Bytes()
}

// String prints k's public ID, never its private bytes.
func (k Key) String() string { return "trust.Key(" + k.ID() + ")" }

// GoString is String, so %#v does not print private bytes either.
func (k Key) GoString() string { return k.String() }

// ID is the hex of the first 16 bytes of sha256(Sign). It is how records
// and certificates name their signer.
func (p PublicKey) ID() string {
	if len(p.Sign) == 0 {
		return ""
	}
	s := sha256.Sum256(p.Sign)
	return hex.EncodeToString(s[:16])
}

// Equal reports whether p and q are the same public key pair.
func (p PublicKey) Equal(q PublicKey) bool {
	return p.Sign.Equal(q.Sign) && string(p.Box) == string(q.Box)
}

// Validate checks that p holds a well-formed Ed25519 and X25519 key.
func (p PublicKey) Validate() error {
	if len(p.Sign) != ed25519.PublicKeySize {
		return errors.New("signing key must be 32 bytes")
	}
	if _, err := ecdh.X25519().NewPublicKey(p.Box); err != nil {
		return errors.New("box key must be a 32-byte X25519 key")
	}
	return nil
}

// Verify reports whether sig is p's signature over msg.
func (p PublicKey) Verify(msg, sig []byte) bool {
	if len(p.Sign) != ed25519.PublicKeySize || len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(p.Sign, msg, sig)
}

// clone returns a deep copy of p.
func (p PublicKey) clone() PublicKey {
	return PublicKey{
		Sign: append(ed25519.PublicKey(nil), p.Sign...),
		Box:  append([]byte(nil), p.Box...),
	}
}

// NewID returns 16 random bytes in hex, for person and device IDs.
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("trust: make ID: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}
