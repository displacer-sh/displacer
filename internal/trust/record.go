package trust

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// recordDomain separates record signatures from certificate signatures and
// anything else a key might sign.
const recordDomain = "displacer-trust-record-v1"

// Record is one signed entry in a team's log. Records form a hash chain:
// each names the hash of the one before it. Make one with [Sign] and check
// it with [State.Apply].
type Record struct {
	// Team is the team's ID, the same on every record of a log.
	Team string `json:"team"`
	// Seq is the record's position, 1 for the first. No record has seq 0.
	Seq uint64 `json:"seq"`
	// Prev is the previous record's [Record.Hash], or "" for seq 1.
	Prev string `json:"prev"`
	// Kind says what the record does, one of the Kind constants.
	Kind string `json:"kind"`
	// Body is the kind's body as compact JSON. The signature covers these
	// exact bytes, so they're never re-encoded. [DecodeBody] reads them.
	Body json.RawMessage `json:"body"`
	// At is when the record was signed, in UTC.
	At time.Time `json:"at"`
	// Signer is the [PublicKey.ID] of the key that signed it.
	Signer string `json:"signer"`
	// Sig is the Ed25519 signature over the record's other fields.
	Sig []byte `json:"sig"`
}

// Sign makes a record of kind with body, signed by k. Body is encoded to
// JSON once, here, and those bytes are what the signature covers.
// Sign doesn't check that k may sign the record: [State.Apply] does.
func Sign(k Key, team string, seq uint64, prev, kind string, body any, at time.Time) (Record, error) {
	if !k.Valid() {
		return Record{}, errors.New("trust: sign record: no key")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Record{}, fmt.Errorf("trust: encode %s body: %w", kind, err)
	}
	r := Record{
		Team:   team,
		Seq:    seq,
		Prev:   prev,
		Kind:   kind,
		Body:   raw,
		At:     at.UTC().Round(0),
		Signer: k.ID(),
	}
	r.Sig = k.Sign(r.signingBytes())
	return r, nil
}

// signingBytes is what a record's signature covers. Body is used as the
// exact bytes held, never re-encoded.
func (r Record) signingBytes() []byte {
	var e encoder
	e.string(recordDomain)
	e.string(r.Team)
	e.uint64(r.Seq)
	e.string(r.Prev)
	e.string(r.Kind)
	e.bytes(r.Body)
	e.time(r.At)
	e.string(r.Signer)
	return e.buf
}

// Hash is the hex sha256 of the signed bytes and the signature. The next
// record's Prev is this.
func (r Record) Hash() string {
	var e encoder
	e.bytes(r.signingBytes())
	e.bytes(r.Sig)
	s := sha256.Sum256(e.buf)
	return hex.EncodeToString(s[:])
}

// Verify checks that pub signed r and that pub is the key r names. It
// doesn't check that the key may sign r: [State.Apply] does.
func (r Record) Verify(pub PublicKey) error {
	if pub.ID() != r.Signer {
		return fmt.Errorf("trust: record %d: signer %s is not key %s", r.Seq, r.Signer, pub.ID())
	}
	if !pub.Verify(r.signingBytes(), r.Sig) {
		return fmt.Errorf("trust: record %d: bad signature", r.Seq)
	}
	return nil
}

// canonicalBody reports whether body is the exact bytes encoding/json
// writes for it, so a record survives being written and read back with
// its signature intact.
func canonicalBody(body json.RawMessage) bool {
	if len(body) == 0 {
		return false
	}
	out, err := json.Marshal(body)
	return err == nil && bytes.Equal(out, body)
}
