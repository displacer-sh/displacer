// Package agentlog keeps an agent's own recent log records so a person
// can read them from a laptop (wire.OpAgentLogs). A slog handler wrapped
// around the agent's usual one masks secrets in each record (package
// redact), passes it on, and adds it to a ring bounded by count and by
// bytes. A file under the agent's state directory, rotated at a size cap,
// keeps the records across restarts. Logging never waits on a reader or
// on the disk: a slow reader misses records and is told how many, and a
// file write that can't keep up is dropped.
package agentlog

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"displacer.sh/displacer/internal/wire"
)

// Defaults for Options.
const (
	// DefaultMax is Options.Max when it is 0.
	DefaultMax = 10000
	// DefaultMaxBytes is Options.MaxBytes when it is 0.
	DefaultMaxBytes = 4 << 20
	// DefaultFileMax is Options.FileMax when it is 0.
	DefaultFileMax = 4 << 20
)

// followBuffer is how many records a follower may fall behind before it
// misses some.
const followBuffer = 512

// Options says how much a Store keeps.
type Options struct {
	// Max is how many records are kept in memory; 0 means DefaultMax.
	Max int
	// MaxBytes is roughly how large those records may be in total; 0
	// means DefaultMaxBytes.
	MaxBytes int
	// Dir is where the log file goes. "" keeps records in memory only.
	Dir string
	// FileMax is how large the log file grows before it's rotated, with
	// one old file kept; 0 means DefaultFileMax.
	FileMax int64
}

// Store is an agent's recent log records.
type Store struct {
	o    Options
	mu   sync.Mutex
	ring []wire.LogRecord // a circular buffer of o.Max
	head int              // the oldest record's index
	n    int
	size int // the kept records' total size
	subs map[*follower]struct{}
	file *fileSink // nil without Dir
}

// follower is one reader following the log.
type follower struct {
	ch      chan wire.LogRecord
	dropped int // records it missed since it last looked, under Store.mu
}

// Open makes a Store. With a Dir it reads back the records an earlier run
// left there and starts writing new ones. If the file can't be used the
// Store keeps records in memory only, and the error says why.
func Open(o Options) (*Store, error) {
	if o.Max <= 0 {
		o.Max = DefaultMax
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	if o.FileMax <= 0 {
		o.FileMax = DefaultFileMax
	}
	s := &Store{o: o, ring: make([]wire.LogRecord, o.Max), subs: map[*follower]struct{}{}}
	if o.Dir == "" {
		return s, nil
	}
	for _, r := range readBack(o.Dir) {
		s.keep(r)
	}
	f, err := openFile(o.Dir, o.FileMax)
	if err != nil {
		return s, err
	}
	s.file = f
	return s, nil
}

// Close stops writing the file once what's queued is written. Records
// added after Close are kept in memory only.
func (s *Store) Close() error {
	s.mu.Lock()
	f := s.file
	s.file = nil
	s.mu.Unlock()
	if f == nil {
		return nil
	}
	return f.close()
}

// Add keeps r, hands it to followers and queues it for the file.
func (s *Store) Add(r wire.LogRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keep(r)
	for f := range s.subs {
		select {
		case f.ch <- r:
		default:
			f.dropped++
		}
	}
	if s.file != nil {
		s.file.write(r)
	}
}

// keep puts r in the ring, dropping the oldest records to stay in bounds.
func (s *Store) keep(r wire.LogRecord) {
	sz := recordSize(r)
	for s.n > 0 && (s.n == len(s.ring) || s.size+sz > s.o.MaxBytes) {
		s.size -= recordSize(s.ring[s.head])
		s.ring[s.head] = wire.LogRecord{}
		s.head = (s.head + 1) % len(s.ring)
		s.n--
	}
	s.ring[(s.head+s.n)%len(s.ring)] = r
	s.n++
	s.size += sz
}

// recordSize is roughly what r takes in memory.
func recordSize(r wire.LogRecord) int {
	n := 64 + len(r.Level) + len(r.Msg)
	for _, a := range r.Attrs {
		n += 32 + len(a.Key) + len(a.Value)
	}
	return n
}

// Query is which records to read.
type Query struct {
	// Min is the lowest level read.
	Min slog.Level
	// Since drops records older than this; zero means no bound.
	Since time.Time
	// Tail keeps only the newest this many; 0 means all.
	Tail int
}

// QueryOf is p as a Query, by the clock now. A level name is matched
// without regard to case, and Within narrows Since when it's the later
// bound.
func QueryOf(p wire.AgentLogsParams, now time.Time) (Query, error) {
	q := Query{Min: slog.LevelDebug, Since: p.Since, Tail: max(p.Tail, 0)}
	if p.Level != "" {
		if err := q.Min.UnmarshalText([]byte(strings.ToUpper(p.Level))); err != nil {
			return q, err
		}
	}
	if p.Within > 0 {
		if w := now.Add(-p.Within); w.After(q.Since) {
			q.Since = w
		}
	}
	return q, nil
}

// match reports whether r is one q asks for. A record whose level this
// build can't read is shown rather than hidden.
func (q Query) match(r wire.LogRecord) bool {
	if !q.Since.IsZero() && r.Time.Before(q.Since) {
		return false
	}
	var l slog.Level
	if l.UnmarshalText([]byte(r.Level)) != nil {
		return true
	}
	return l >= q.Min
}

// Read is the kept records q asks for, oldest first.
func (s *Store) Read(q Query) []wire.LogRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked(q)
}

// readLocked is Read with s.mu held.
func (s *Store) readLocked(q Query) []wire.LogRecord {
	var out []wire.LogRecord
	for i := range s.n {
		if r := s.ring[(s.head+i)%len(s.ring)]; q.match(r) {
			out = append(out, r)
		}
	}
	if q.Tail > 0 && len(out) > q.Tail {
		out = out[len(out)-q.Tail:]
	}
	return out
}

// Follow sends the records q asks for to emit, then a record marked End.
// With follow it then sends new records as they come until ctx ends,
// which returns nil. When the follower fell behind, a record with Dropped
// set says how many it missed. Follow returns emit's first error.
func (s *Store) Follow(ctx context.Context, q Query, follow bool, emit func(wire.LogRecord) error) error {
	s.mu.Lock()
	backlog := s.readLocked(q)
	var f *follower
	if follow {
		f = &follower{ch: make(chan wire.LogRecord, followBuffer)}
		s.subs[f] = struct{}{}
	}
	s.mu.Unlock()
	if f != nil {
		defer func() {
			s.mu.Lock()
			delete(s.subs, f)
			s.mu.Unlock()
		}()
	}
	for _, r := range backlog {
		if err := emit(r); err != nil {
			return err
		}
	}
	if err := emit(wire.LogRecord{End: true}); err != nil || f == nil {
		return err
	}
	q.Tail = 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case r := <-f.ch:
			if n := s.missed(f); n > 0 {
				if err := emit(wire.LogRecord{Time: r.Time, Dropped: n}); err != nil {
					return err
				}
			}
			if !q.match(r) {
				continue
			}
			if err := emit(r); err != nil {
				return err
			}
		}
	}
}

// missed is how many records f missed since it last asked, and resets it.
func (s *Store) missed(f *follower) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := f.dropped
	f.dropped = 0
	return n
}

// Serve is node.Options.AgentLogs: the records p asks for, by this
// machine's clock.
func (s *Store) Serve(ctx context.Context, p wire.AgentLogsParams, emit func(wire.LogRecord) error) error {
	q, err := QueryOf(p, time.Now())
	if err != nil {
		return err
	}
	return s.Follow(ctx, q, p.Follow, emit)
}
