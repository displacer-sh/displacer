package wire

import (
	"encoding/binary"
	"errors"
	"io"
)

// maxFrame is the longest chunk Unframe accepts.
const maxFrame = 1 << 20

// Frame reads r and returns it framed. An error reading r is returned as
// is, and the end marker is never written.
//
// A framed body is chunks, each a 4-byte big-endian length then that many
// bytes, ended by a zero length. A volumeIn body is framed, so a sender
// that fails part way (and closes the stream) can't pass for one that
// finished: an archive format's own end marker isn't always checked.
func Frame(r io.Reader) io.Reader { return &framer{r: r, buf: make([]byte, 4+64<<10)} }

// framer is the reader Frame returns. pending is the part of the current
// chunk, header included, not yet read out.
type framer struct {
	r       io.Reader
	buf     []byte
	pending []byte
	done    bool
}

// Read returns the next bytes of the framed body, reading a new chunk from
// the source when the last one is used up.
func (f *framer) Read(p []byte) (int, error) {
	for len(f.pending) == 0 {
		if f.done {
			return 0, io.EOF
		}
		n, err := f.r.Read(f.buf[4:])
		if n > 0 {
			binary.BigEndian.PutUint32(f.buf, uint32(n))
			f.pending = f.buf[:4+n]
			break
		}
		if errors.Is(err, io.EOF) {
			f.pending, f.done = []byte{0, 0, 0, 0}, true
			break
		}
		if err != nil {
			return 0, err
		}
	}
	n := copy(p, f.pending)
	f.pending = f.pending[n:]
	return n, nil
}

// Unframe reads a framed body from r. It ends with io.EOF at the end
// marker, and with io.ErrUnexpectedEOF if r ends before it.
func Unframe(r io.Reader) io.Reader { return &unframer{r: r} }

// unframer is the reader Unframe returns. left is how much of the current
// chunk is still to come.
type unframer struct {
	r    io.Reader
	left uint32
	done bool
}

// Read returns the next bytes of the body, reading a chunk header first
// when the last chunk is used up.
func (u *unframer) Read(p []byte) (int, error) {
	if u.done {
		return 0, io.EOF
	}
	if u.left == 0 {
		var h [4]byte
		if _, err := io.ReadFull(u.r, h[:]); err != nil {
			return 0, unexpected(err)
		}
		u.left = binary.BigEndian.Uint32(h[:])
		if u.left == 0 {
			u.done = true
			return 0, io.EOF
		}
		if u.left > maxFrame {
			return 0, errors.New("frame too long")
		}
	}
	if uint32(len(p)) > u.left {
		p = p[:u.left]
	}
	n, err := u.r.Read(p)
	u.left -= uint32(n)
	if err != nil && n == 0 {
		return 0, unexpected(err)
	}
	return n, nil
}

// unexpected turns a plain end of stream into io.ErrUnexpectedEOF, since
// a framed body only ends at its end marker.
func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}
