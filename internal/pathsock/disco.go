package pathsock

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net/netip"
)

// A path packet is a ping or a pong between the two ends of a link:
//
//	magic (4) | type (1) | tx (12) | [pong: seen ip (16) | seen port (2)] | mac (16)
//
// The mac is HMAC-SHA256 under the link's key, truncated to 16 bytes, of
// everything before it. QUIC never starts a packet with a zero byte, and
// STUN's second byte is 0x01 or 0x11 for the messages it sends.
var magic = [4]byte{0x00, 'D', 'X', 'P'}

const (
	typePing = 1
	typePong = 2

	txLen   = 12
	macLen  = 16
	headLen = len(magic) + 1 + txLen
	pingLen = headLen + macLen
	pongLen = headLen + 18 + macLen
)

// tx identifies one ping, so its pong can be matched to it.
type tx [txLen]byte

func newTx() tx {
	var t tx
	_, _ = rand.Read(t[:])
	return t
}

// isPath reports whether b is a path packet rather than QUIC or STUN.
func isPath(b []byte) bool {
	return len(b) >= pingLen && [4]byte(b[:4]) == magic
}

// message is a decoded ping or pong.
type message struct {
	typ  byte
	tx   tx
	seen netip.AddrPort // a pong's: where the ping came from
}

// mac is the truncated HMAC of b under key.
func mac(key, b []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(b)
	return h.Sum(nil)[:macLen]
}

// encode makes the packet for m under key.
func encode(key []byte, m message) []byte {
	b := make([]byte, 0, pongLen)
	b = append(b, magic[:]...)
	b = append(b, m.typ)
	b = append(b, m.tx[:]...)
	if m.typ == typePong {
		ip := m.seen.Addr().As16()
		b = append(b, ip[:]...)
		b = binary.BigEndian.AppendUint16(b, m.seen.Port())
	}
	return append(b, mac(key, b)...)
}

var errBadPacket = errors.New("bad path packet")

// decode checks b's mac under key and decodes it.
func decode(key, b []byte) (message, error) {
	if !isPath(b) || len(key) == 0 {
		return message{}, errBadPacket
	}
	body, sum := b[:len(b)-macLen], b[len(b)-macLen:]
	if !hmac.Equal(sum, mac(key, body)) {
		return message{}, errBadPacket
	}
	m := message{typ: body[4], tx: tx(body[5:headLen])}
	switch {
	case m.typ == typePing && len(b) == pingLen:
	case m.typ == typePong && len(b) == pongLen:
		ip := netip.AddrFrom16([16]byte(body[headLen : headLen+16])).Unmap()
		m.seen = netip.AddrPortFrom(ip, binary.BigEndian.Uint16(body[headLen+16:]))
	default:
		return message{}, errBadPacket
	}
	return m, nil
}
