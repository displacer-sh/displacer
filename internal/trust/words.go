package trust

import (
	"crypto/sha256"

	"github.com/tyler-smith/go-bip39/wordlists"
)

// wordsDomain separates the words' hash from every other use of a key.
const wordsDomain = "displacer-trust-words-v1"

// WordCount is how many words Words returns.
const WordCount = 6

// Words returns six words from the BIP39 English list, derived from
// sha256 of both halves of p. Two people compare them to check they see
// the same key. Each word carries 11 bits, so six carry 66.
func Words(p PublicKey) []string {
	var e encoder
	e.string(wordsDomain)
	e.bytes(p.Sign)
	e.bytes(p.Box)
	sum := sha256.Sum256(e.buf)

	list := wordlists.English
	out := make([]string, 0, WordCount)
	var acc uint32
	bits := 0
	for _, b := range sum {
		acc = acc<<8 | uint32(b)
		bits += 8
		if bits >= 11 {
			bits -= 11
			out = append(out, list[(acc>>bits)&0x7ff])
			acc &= 1<<bits - 1
			if len(out) == WordCount {
				break
			}
		}
	}
	return out
}
