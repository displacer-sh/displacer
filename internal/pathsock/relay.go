package pathsock

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"sync"
)

// relayQueue is how many datagrams may wait to go out on a relayed stream.
// A full queue drops the next one, as a router's would, so QUIC sees loss
// and slows down instead of piling up delay behind a slow relay.
const relayQueue = 512

// maxDatagram is the largest datagram a path carries. QUIC keeps to 1,280
// bytes with path MTU discovery off, so this leaves room.
const maxDatagram = 1500

// relayPath carries datagrams on a stream relayed by another node, each as
// a 2-byte length and the datagram.
type relayPath struct {
	c    net.Conn
	out  chan []byte
	done chan struct{}
	once sync.Once
}

// newRelayPath starts reading datagrams from c, giving each to deliver,
// and writing what send queues. It ends when c fails or close is called,
// and then calls ended.
func newRelayPath(c net.Conn, deliver func([]byte), ended func(*relayPath)) *relayPath {
	r := &relayPath{c: c, out: make(chan []byte, relayQueue), done: make(chan struct{})}
	go r.write()
	go func() {
		r.read(deliver)
		r.close()
		ended(r)
	}()
	return r
}

// send queues a datagram, or drops it if the queue is full or the path is
// closed. It reports whether it queued it.
func (r *relayPath) send(b []byte) bool {
	select {
	case <-r.done:
		return false
	default:
	}
	select {
	case r.out <- b:
		return true
	default:
		return false
	}
}

func (r *relayPath) write() {
	w := bufio.NewWriterSize(r.c, 64<<10)
	var hdr [2]byte
	for {
		var b []byte
		select {
		case b = <-r.out:
		case <-r.done:
			return
		}
		binary.BigEndian.PutUint16(hdr[:], uint16(len(b)))
		_, _ = w.Write(hdr[:])
		_, _ = w.Write(b)
		if len(r.out) == 0 {
			if w.Flush() != nil {
				r.close()
				return
			}
		}
	}
}

func (r *relayPath) read(deliver func([]byte)) {
	br := bufio.NewReaderSize(r.c, 64<<10)
	var hdr [2]byte
	for {
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return
		}
		n := int(binary.BigEndian.Uint16(hdr[:]))
		if n == 0 || n > maxDatagram {
			return
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(br, b); err != nil {
			return
		}
		deliver(b)
	}
}

// close ends the path and its stream.
func (r *relayPath) close() {
	r.once.Do(func() {
		close(r.done)
		_ = r.c.Close()
	})
}
