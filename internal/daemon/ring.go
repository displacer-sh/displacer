package daemon

// ring keeps the newest values up to its capacity, oldest first.
type ring[T any] struct {
	buf  []T
	next int // where the next value goes
	full bool
}

// newRing is an empty ring that holds capacity values, at least one.
func newRing[T any](capacity int) *ring[T] { return &ring[T]{buf: make([]T, max(capacity, 1))} }

// push adds v, dropping the oldest value when the ring is full.
func (r *ring[T]) push(v T) {
	r.buf[r.next] = v
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
}

// items is a copy of what the ring holds, oldest first.
func (r *ring[T]) items() []T {
	if !r.full {
		return append(make([]T, 0, r.next), r.buf[:r.next]...)
	}
	out := make([]T, 0, len(r.buf))
	out = append(out, r.buf[r.next:]...)
	return append(out, r.buf[:r.next]...)
}

// last is the newest value, if any.
func (r *ring[T]) last() (T, bool) {
	if !r.full && r.next == 0 {
		var zero T
		return zero, false
	}
	return r.buf[(r.next-1+len(r.buf))%len(r.buf)], true
}
