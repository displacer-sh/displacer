package eventlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// segment is one rotated file of the log.
type segment struct {
	path string
	size int64
	// mod is the time of its last write in Unix nanoseconds.
	mod int64
}

// segmentsLocked lists the rotated segments, oldest first, since their
// names sort by rotation time. A segment removed while the directory is
// being read is left out.
func (l *Log) segmentsLocked() ([]segment, error) {
	ents, err := os.ReadDir(l.o.Dir)
	if err != nil {
		return nil, err
	}
	var out []segment
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || n == current || !strings.HasPrefix(n, "events-") || !strings.HasSuffix(n, ".jsonl") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, segment{filepath.Join(l.o.Dir, n), fi.Size(), fi.ModTime().UnixNano()})
	}
	slices.SortFunc(out, func(a, b segment) int { return strings.Compare(a.path, b.path) })
	return out, nil
}

// pruneLocked removes segments older than MaxAge, then the oldest while the
// log, with the current file grown to a full segment, would take more than
// MaxSize. The current file is never removed.
func (l *Log) pruneLocked() error {
	segs, err := l.segmentsLocked()
	if err != nil {
		return err
	}
	var errs []error
	remove := func(s segment) {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	if l.o.MaxAge > 0 {
		cutoff := l.o.Now().Add(-l.o.MaxAge).UnixNano()
		kept := segs[:0]
		for _, s := range segs {
			if s.mod < cutoff {
				remove(s)
			} else {
				kept = append(kept, s)
			}
		}
		segs = kept
	}
	if l.o.MaxSize > 0 {
		total := max(l.size, l.segSize)
		for _, s := range segs {
			total += s.size
		}
		for len(segs) > 0 && total > l.o.MaxSize {
			remove(segs[0])
			total -= segs[0].size
			segs = segs[1:]
		}
	}
	return errors.Join(errs...)
}

// Tail returns up to n of the newest lines, oldest first. Lines that are
// not JSON (a write cut short by a crash) are skipped.
func (l *Log) Tail(n int) ([]json.RawMessage, error) {
	out, _, err := l.Newest(n, nil)
	slices.Reverse(out)
	return out, err
}

// Newest returns up to n of the newest lines that keep accepts, newest
// first (any line when keep is nil), and whether there is an older one it
// would accept too. Lines that are not JSON are skipped. It reads the
// segments newest first and stops once it has n, so a page of recent
// history doesn't read the whole log. A segment pruned while it runs is
// skipped.
func (l *Log) Newest(n int, keep func(json.RawMessage) bool) ([]json.RawMessage, bool, error) {
	if n <= 0 {
		return nil, false, nil
	}
	l.mu.Lock()
	segs, err := l.segmentsLocked()
	l.mu.Unlock()
	if err != nil {
		return nil, false, err
	}
	paths := []string{filepath.Join(l.o.Dir, current)}
	for i := len(segs) - 1; i >= 0; i-- {
		paths = append(paths, segs[i].path)
	}
	var out []json.RawMessage
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, false, err
		}
		lines := bytes.Split(data, []byte{'\n'})
		for i := len(lines) - 1; i >= 0; i-- {
			line := bytes.TrimSpace(lines[i])
			if len(line) == 0 || !json.Valid(line) || keep != nil && !keep(line) {
				continue
			}
			if len(out) == n {
				return out, true, nil
			}
			out = append(out, json.RawMessage(line))
		}
	}
	return out, false, nil
}
