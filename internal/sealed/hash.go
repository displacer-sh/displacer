package sealed

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
)

// hashDomain separates this hash from any other sha256 Displacer computes.
const hashDomain = "displacer.sealed.envelope.v1\x00"

// Hash returns the lower-case hex sha256 of a fixed encoding of every
// field. It's what an admin signs in an env.set record, and what a node
// compares with that record before it trusts an envelope. The encoding
// must not change, since every signed record depends on it.
//
// The encoding is the domain string, then the env name, the version
// (8 bytes big-endian), the number of recipients and each ID, and the
// data. Every string and byte slice is prefixed by its length (8 bytes
// big-endian), so no two envelopes encode alike. Recipients are hashed in
// the order given, so an unsorted list hashes differently from the sorted
// one Seal makes.
func (e Envelope) Hash() string {
	h := sha256.New()
	h.Write([]byte(hashDomain))
	writeBytes(h, []byte(e.Env))
	writeUint(h, e.Version)
	writeUint(h, uint64(len(e.Recipients)))
	for _, id := range e.Recipients {
		writeBytes(h, []byte(id))
	}
	writeBytes(h, e.Data)
	return hex.EncodeToString(h.Sum(nil))
}

// writeUint writes n to h as 8 bytes, big-endian.
func writeUint(h hash.Hash, n uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], n)
	h.Write(b[:])
}

// writeBytes writes b's length, then b, to h.
func writeBytes(h hash.Hash, b []byte) {
	writeUint(h, uint64(len(b)))
	h.Write(b)
}
