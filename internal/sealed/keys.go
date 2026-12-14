package sealed

import (
	"errors"
	"strings"

	"filippo.io/age"
)

// KeySize is the length of a raw X25519 key, public or private.
const KeySize = 32

// age only builds X25519 recipients and identities from their bech32
// strings (age1... and AGE-SECRET-KEY-1...), and its bech32 package is
// internal. So the encoder below is a copy of the part of it we need: plain
// BIP173 bech32 without the 90-character limit. It's encoding, not
// cryptography. age parses and checks the result.

// bech32Charset maps 5-bit values to bech32's characters.
const bech32Charset = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

// bech32Generator holds the coefficients of bech32's checksum polynomial.
var bech32Generator = [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}

// newRecipient builds an age recipient from a raw X25519 public key.
//
// age marks its X25519 recipients deprecated because they aren't
// post-quantum. They're used on purpose: every device and machine in a
// team holds an X25519 encryption key, published in its signed record,
// and that's the key environments are sealed to.
func newRecipient(box []byte) (*age.X25519Recipient, error) {
	if len(box) != KeySize {
		return nil, errors.New("public key is not 32 bytes")
	}
	r, err := age.ParseX25519Recipient(bech32Encode("age", box)) //nolint:staticcheck // X25519 by design
	if err != nil {
		return nil, errors.New("invalid X25519 public key")
	}
	return r, nil
}

// newIdentity builds an age identity from a raw X25519 private key. The
// bech32 string it goes through is a Go string and can't be zeroed. Its
// error never wraps age's, which could quote the key.
func newIdentity(box []byte) (*age.X25519Identity, error) {
	if len(box) != KeySize {
		return nil, errors.New("private key is not 32 bytes")
	}
	id, err := age.ParseX25519Identity(strings.ToUpper(bech32Encode("age-secret-key-", box)))
	if err != nil {
		return nil, errors.New("invalid X25519 private key")
	}
	return id, nil
}

// bech32Encode encodes data under a lower-case human-readable part.
func bech32Encode(hrp string, data []byte) string {
	values := toBase32(data)
	var b strings.Builder
	b.Grow(len(hrp) + 1 + len(values) + 6)
	b.WriteString(hrp)
	b.WriteByte('1')
	for _, v := range values {
		b.WriteByte(bech32Charset[v])
	}
	for _, v := range bech32Checksum(hrp, values) {
		b.WriteByte(bech32Charset[v])
	}
	return b.String()
}

// toBase32 regroups 8-bit bytes into 5-bit values, zero-padding the last.
func toBase32(data []byte) []byte {
	out := make([]byte, 0, (len(data)*8+4)/5)
	var acc uint32
	var bits uint
	for _, v := range data {
		acc = acc<<8 | uint32(v)
		bits += 8
		for bits >= 5 {
			bits -= 5
			out = append(out, byte(acc>>bits)&31)
		}
	}
	if bits > 0 {
		out = append(out, byte(acc<<(5-bits))&31)
	}
	return out
}

// bech32Checksum returns the six 5-bit checksum values for hrp and values.
func bech32Checksum(hrp string, values []byte) []byte {
	in := make([]byte, 0, 2*len(hrp)+1+len(values)+6)
	for i := 0; i < len(hrp); i++ {
		in = append(in, hrp[i]>>5)
	}
	in = append(in, 0)
	for i := 0; i < len(hrp); i++ {
		in = append(in, hrp[i]&31)
	}
	in = append(in, values...)
	in = append(in, 0, 0, 0, 0, 0, 0)
	mod := bech32Polymod(in) ^ 1
	sum := make([]byte, 6)
	for i := range sum {
		sum[i] = byte(mod>>(5*(5-i))) & 31
	}
	return sum
}

// bech32Polymod computes bech32's BCH checksum over values.
func bech32Polymod(values []byte) uint32 {
	chk := uint32(1)
	for _, v := range values {
		top := chk >> 25
		chk = (chk&0x1ffffff)<<5 ^ uint32(v)
		for i := range 5 {
			if top>>i&1 == 1 {
				chk ^= bech32Generator[i]
			}
		}
	}
	return chk
}
