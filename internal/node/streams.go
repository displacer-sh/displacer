package node

import (
	"context"
	"net"
	"sync"
)

// session is a link streams arrive on: a *tunnel.Peer.
type session interface {
	Close() error
	Done() <-chan struct{}
}

// openStream is one stream in the book.
type openStream struct {
	conn   net.Conn
	cancel context.CancelFunc // ends the work the stream asked for
}

// sessionStreams is one session's open streams and who's on its other end.
type sessionStreams struct {
	device  string // the TLS fingerprint of the other end
	owner   string // the person's, "" for another machine
	streams map[*openStream]struct{}
}

// streamBook is the sessions streams arrived on that may still be open,
// so the runtime can cut off one device or one person without touching
// anyone else's. A session is forgotten once it has ended with no stream
// open.
type streamBook struct {
	mu       sync.Mutex
	sessions map[session]*sessionStreams
}

// add records a stream c on sess, from device and owner; cancel ends its
// work. The returned func forgets the stream when it is done.
func (b *streamBook) add(sess session, device, owner string, c net.Conn, cancel context.CancelFunc) func() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sessions == nil {
		b.sessions = map[session]*sessionStreams{}
	}
	b.pruneLocked()
	s := b.sessions[sess]
	if s == nil {
		s = &sessionStreams{device: device, owner: owner, streams: map[*openStream]struct{}{}}
		b.sessions[sess] = s
	}
	st := &openStream{conn: c, cancel: cancel}
	s.streams[st] = struct{}{}
	return func() {
		b.mu.Lock()
		delete(s.streams, st)
		b.mu.Unlock()
	}
}

// pruneLocked forgets sessions that ended with no stream open.
func (b *streamBook) pruneLocked() {
	for sess, s := range b.sessions {
		if len(s.streams) > 0 {
			continue
		}
		select {
		case <-sess.Done():
			delete(b.sessions, sess)
		default:
		}
	}
}

// cut closes every session that match picks, and every stream open on
// them, and reports how many streams that closed.
func (b *streamBook) cut(match func(*sessionStreams) bool) int {
	b.mu.Lock()
	var sessions []session
	var streams []*openStream
	for sess, s := range b.sessions {
		if !match(s) {
			continue
		}
		sessions = append(sessions, sess)
		for st := range s.streams {
			streams = append(streams, st)
		}
		delete(b.sessions, sess)
	}
	b.mu.Unlock()
	for _, st := range streams {
		st.cancel()
		_ = st.conn.Close()
	}
	for _, sess := range sessions {
		_ = sess.Close()
	}
	return len(streams)
}

// Disconnect cuts off one device: it closes every session from the
// certificate with fingerprint fp and every stream open on them. Its
// containers and data stay. Refusing the device's next connection is the
// caller's (the mesh's) to do.
func (r *Runtime) Disconnect(fp string) {
	if fp == "" {
		return
	}
	n := r.streams.cut(func(s *sessionStreams) bool { return s.device == fp })
	r.opts.Log.Info("device disconnected", "device", shortFP(fp), "streams", n)
}

// shortFP is enough of a fingerprint to name it in a log.
func shortFP(fp string) string {
	if len(fp) > 16 {
		return fp[:16]
	}
	return fp
}
