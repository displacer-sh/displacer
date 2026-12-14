// Package eventlog keeps a node's events on disk as JSON lines, so their
// history outlives the process, and optionally copies each line to another
// writer (stdout) for people who collect logs themselves.
//
// The log is a directory: events.jsonl is written to, and is rotated into
// events-<time>.jsonl segments when it grows past a share of the size cap,
// once a day, and each time the log is opened. Segments are removed once
// their newest event is older than MaxAge, and the oldest go first while
// the whole log takes more than MaxSize, whichever limit is hit first.
//
// Hand-written rather than lumberjack, which neither rotates by time nor
// caps the total size.
package eventlog

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	// current is the file being written to.
	current = "events.jsonl"
	// segments is how many pieces the size cap is split into: a cap of
	// MaxSize keeps at least (segments-1)/segments of it when full.
	segments = 8
	// minSegment and maxSegment bound a segment's size.
	minSegment = 64 << 10
	maxSegment = 8 << 20
	// rotateEvery starts a new segment at least this often, so age limits
	// remove events in pieces of about a day.
	rotateEvery = 24 * time.Hour
)

// Options configure a Log.
type Options struct {
	// Dir is the log's directory. Open creates it if it's missing.
	Dir string
	// MaxAge and MaxSize limit the history kept. 0 is no limit.
	MaxAge  time.Duration
	MaxSize int64
	// Stdout, if set, gets a copy of every line.
	Stdout io.Writer
	// Log is where the event log reports its own trouble, such as a disk
	// that won't take writes. Nil discards it.
	Log *slog.Logger
	// Now is the clock. Nil means time.Now; tests set a fake one.
	Now func() time.Time
}

// Log is an open event log. It is safe for concurrent use.
type Log struct {
	o       Options
	segSize int64

	mu      sync.Mutex
	f       *os.File
	size    int64     // of the current file
	started time.Time // when the current file was begun
	failing bool      // the last write failed (logged once)
	closed  bool
}

// Open opens the log in o.Dir, starting a new segment.
func Open(o Options) (*Log, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("event log: %w", err)
	}
	l := &Log{o: o, segSize: segmentSize(o.MaxSize)}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.rotateLocked(); err != nil {
		return nil, fmt.Errorf("event log: %w", err)
	}
	return l, nil
}

// segmentSize is how large the current file may grow before it is rotated:
// a share of maxSize, within minSegment and maxSegment, or maxSegment when
// there is no size cap.
func segmentSize(maxSize int64) int64 {
	if maxSize <= 0 {
		return maxSegment
	}
	return min(max(maxSize/segments, minSegment), maxSegment)
}

// Write appends v as one JSON line. A failure to write to disk is logged
// once, not returned: losing history must not stop the caller.
func (l *Log) Write(v any) {
	line, err := json.Marshal(v)
	if err != nil {
		l.o.Log.Warn("event log: encoding an event", "err", err)
		return
	}
	line = append(line, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	if l.o.Stdout != nil {
		_, _ = l.o.Stdout.Write(line)
	}
	err = l.writeLocked(line)
	switch {
	case err != nil && !l.failing:
		l.o.Log.Warn("event log: writing to disk; events are not kept until this is fixed", "dir", l.o.Dir, "err", err)
		l.failing = true
	case err == nil && l.failing:
		l.o.Log.Info("event log: writing again", "dir", l.o.Dir)
		l.failing = false
	}
}

// writeLocked appends line to the current file, rotating first when the
// file would grow past a segment, is a day old, or isn't open.
func (l *Log) writeLocked(line []byte) error {
	full := l.size > 0 && l.size+int64(len(line)) > l.segSize
	if l.f == nil || full || l.o.Now().Sub(l.started) >= rotateEvery {
		if err := l.rotateLocked(); err != nil {
			return err
		}
	}
	n, err := l.f.Write(line)
	l.size += int64(n)
	return err
}

// rotateLocked moves a non-empty current file aside as a segment, opens a
// new one and removes what the limits no longer allow.
func (l *Log) rotateLocked() error {
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
	cur := filepath.Join(l.o.Dir, current)
	if fi, err := os.Stat(cur); err == nil && fi.Size() > 0 {
		seg := filepath.Join(l.o.Dir, segmentName(l.o.Now()))
		if err := os.Rename(cur, seg); err != nil {
			return err
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(cur, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	l.f, l.size, l.started = f, 0, l.o.Now()
	if err := l.pruneLocked(); err != nil {
		l.o.Log.Warn("event log: removing old events", "err", err)
	}
	return nil
}

// segmentName is the name a segment rotated at t gets. Names sort in the
// order of their rotation times.
func segmentName(t time.Time) string {
	return "events-" + t.UTC().Format("20060102T150405.000000000Z") + ".jsonl"
}

// Close closes the current file; later writes are dropped.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// Dir is where the log is kept.
func (l *Log) Dir() string { return l.o.Dir }
