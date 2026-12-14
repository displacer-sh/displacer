package trust

import (
	"encoding/binary"
	"time"
)

// encoder builds the byte strings records and certificates are signed
// over. Every field is length-prefixed, so no two different field lists
// encode the same.
type encoder struct{ buf []byte }

// bytes appends b with its length as a big-endian uint64 before it.
func (e *encoder) bytes(b []byte) {
	e.buf = binary.BigEndian.AppendUint64(e.buf, uint64(len(b)))
	e.buf = append(e.buf, b...)
}

func (e *encoder) string(s string) { e.bytes([]byte(s)) }

// uint64 appends v as eight big-endian bytes, length-prefixed like the rest.
func (e *encoder) uint64(v uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], v)
	e.bytes(b[:])
}

// bool appends v as one byte, 1 or 0.
func (e *encoder) bool(v bool) {
	if v {
		e.bytes([]byte{1})
		return
	}
	e.bytes([]byte{0})
}

// time encodes t as RFC 3339 with nanoseconds, in UTC.
func (e *encoder) time(t time.Time) { e.string(t.UTC().Format(time.RFC3339Nano)) }
