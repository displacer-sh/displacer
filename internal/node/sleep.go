package node

import (
	"context"
	"net"
	"sync"
	"time"
)

// activity is what one service container's streams and counters did.
type activity struct {
	active int       // streams open now
	last   time.Time // last stream, byte moved, start or wake
	bytes  uint64    // network counters at the last look
}

// sleepBook keeps activity and a lock per service container (by name).
// The lock is held while a container wakes or is put to sleep, so a
// stream waits for a wake and a sleep can't stop a container a stream is
// starting to use. The package doc's "Idle sleep" section gives the rules.
type sleepBook struct {
	mu    sync.Mutex
	acts  map[string]*activity
	locks map[string]*sleepLock
}

// sleepLock is one container's lock: a channel of one, full while it's
// held. users counts those taking or holding it, so forget never drops
// a lock in use and a later taker never gets a second one.
type sleepLock struct {
	ch    chan struct{}
	users int
}

// act is name's activity, made as of now if the book has none. b.mu is
// held.
func (b *sleepBook) act(name string, now time.Time) *activity {
	if b.acts == nil {
		b.acts = map[string]*activity{}
	}
	a := b.acts[name]
	if a == nil {
		a = &activity{last: now}
		b.acts[name] = a
	}
	return a
}

// use is name's lock, counted as in use until done.
func (b *sleepBook) use(name string) *sleepLock {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.locks == nil {
		b.locks = map[string]*sleepLock{}
	}
	l := b.locks[name]
	if l == nil {
		l = &sleepLock{ch: make(chan struct{}, 1)}
		b.locks[name] = l
	}
	l.users++
	return l
}

// done stops counting a use of l.
func (b *sleepBook) done(l *sleepLock) {
	b.mu.Lock()
	defer b.mu.Unlock()
	l.users--
}

// lock takes name's lock, or gives up when ctx ends.
func (b *sleepBook) lock(ctx context.Context, name string) error {
	l := b.use(name)
	select {
	case l.ch <- struct{}{}:
		return nil
	case <-ctx.Done():
		b.done(l)
		return ctx.Err()
	}
}

// tryLock takes name's lock if it is free.
func (b *sleepBook) tryLock(name string) bool {
	l := b.use(name)
	select {
	case l.ch <- struct{}{}:
		return true
	default:
		b.done(l)
		return false
	}
}

// unlock releases name's lock. The holder's use keeps it in the book.
func (b *sleepBook) unlock(name string) {
	b.mu.Lock()
	l := b.locks[name]
	b.mu.Unlock()
	<-l.ch
	b.done(l)
}

// touch marks name used now.
func (b *sleepBook) touch(name string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.act(name, now).last = now
}

// begin notes a stream to name has opened.
func (b *sleepBook) begin(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.act(name, time.Now())
	a.active++
	a.last = time.Now()
}

// end notes a stream to name has closed.
func (b *sleepBook) end(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.act(name, time.Now())
	a.active--
	a.last = time.Now()
}

// observe records name's network counters; a change is use.
func (b *sleepBook) observe(name string, bytes uint64, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a, seen := b.acts[name]
	if !seen {
		a = b.act(name, now)
	} else if a.bytes != bytes {
		a.last = now
	}
	a.bytes = bytes
}

// idle reports whether name has had no stream open and no use for d.
func (b *sleepBook) idle(name string, now time.Time, d time.Duration) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	a := b.act(name, now)
	return a.active == 0 && now.Sub(a.last) >= d
}

// forget drops what the book knows of containers not in keep.
func (b *sleepBook) forget(keep map[string]bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for n, a := range b.acts {
		if !keep[n] && a.active == 0 {
			delete(b.acts, n)
		}
	}
	for n, l := range b.locks {
		if !keep[n] && l.users == 0 {
			delete(b.locks, n)
		}
	}
}

// trackedConn ends its stream in the book when closed.
type trackedConn struct {
	net.Conn
	once sync.Once
	done func()
}

// Close ends the stream in the book, once, and closes the connection.
func (c *trackedConn) Close() error {
	c.once.Do(c.done)
	return c.Conn.Close()
}

// CloseWrite passes a caller's hang-up on to the service. Without it the
// half-close was lost: a keep-alive server never saw EOF, kept its end
// open, and the stream counted as use until the agent restarted. A
// connection that can't half-close is left open, since closing it outright
// would cut off the reply still coming.
func (c *trackedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}
