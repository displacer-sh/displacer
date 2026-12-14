package agentlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"displacer.sh/displacer/internal/wire"
)

// The log file is JSON lines of wire.LogRecord: agent.log, and the one
// before it, agent.log.1. Together they hold at most twice the size cap.
const (
	fileName = "agent.log"
	oldName  = fileName + ".1"
)

// fileQueue is how many records may wait for the disk before new ones are
// dropped.
const fileQueue = 1024

// fileSink writes records to the log file from its own goroutine, which
// close stops and waits for. The fields after once belong to that
// goroutine alone.
type fileSink struct {
	dir  string
	max  int64
	ch   chan wire.LogRecord
	wg   sync.WaitGroup
	once sync.Once

	f       *os.File
	w       *bufio.Writer
	written int64
	// failed is the first write error. The sink stops writing then.
	failed error
}

// openFile opens the log file in dir, creating dir if need be, and starts
// the writer goroutine.
func openFile(dir string, max int64) (*fileSink, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("agent log: %w", err)
	}
	s := &fileSink{dir: dir, max: max, ch: make(chan wire.LogRecord, fileQueue)}
	if err := s.open(); err != nil {
		return nil, fmt.Errorf("agent log: %w", err)
	}
	s.wg.Go(s.run)
	return s, nil
}

// open opens agent.log for appending.
func (s *fileSink) open() error {
	f, err := os.OpenFile(filepath.Join(s.dir, fileName), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	s.f, s.w, s.written = f, bufio.NewWriter(f), st.Size()
	return nil
}

// write queues r, or drops it if the queue is full.
func (s *fileSink) write(r wire.LogRecord) {
	select {
	case s.ch <- r:
	default:
	}
}

// close writes what's queued, then closes the file.
func (s *fileSink) close() error {
	s.once.Do(func() { close(s.ch) })
	s.wg.Wait()
	return s.failed
}

// run writes queued records until the queue is closed, flushing whenever
// it empties, then closes the file.
func (s *fileSink) run() {
	defer func() {
		if s.f != nil {
			s.flush()
			_ = s.f.Close()
		}
	}()
	for r := range s.ch {
		s.put(r)
		if len(s.ch) == 0 {
			s.flush()
		}
	}
}

// put writes r, rotating first if the file is full.
func (s *fileSink) put(r wire.LogRecord) {
	if s.failed != nil {
		return
	}
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	b = append(b, '\n')
	if s.written > 0 && s.written+int64(len(b)) > s.max {
		s.failed = s.rotate()
		if s.failed != nil {
			return
		}
	}
	n, err := s.w.Write(b)
	s.written += int64(n)
	if err != nil {
		s.failed = err
	}
}

// flush writes out the buffer, keeping the first error in s.failed.
func (s *fileSink) flush() {
	if err := s.w.Flush(); err != nil && s.failed == nil {
		s.failed = err
	}
}

// rotate moves agent.log to agent.log.1, replacing the older one, and
// starts a new agent.log.
func (s *fileSink) rotate() error {
	if err := s.w.Flush(); err != nil {
		return err
	}
	if err := s.f.Close(); err != nil {
		return err
	}
	s.f = nil
	if err := os.Rename(filepath.Join(s.dir, fileName), filepath.Join(s.dir, oldName)); err != nil {
		return err
	}
	return s.open()
}

// readBack is the records an earlier run left in dir, oldest first.
// Lines that don't parse (a write cut short) are skipped, and a file that
// is missing or unreadable adds nothing.
func readBack(dir string) []wire.LogRecord {
	var out []wire.LogRecord
	for _, name := range []string{oldName, fileName} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		out = append(out, parseLines(b)...)
	}
	return out
}

// parseLines decodes JSON lines of records, skipping any that don't parse
// and the End markers.
func parseLines(b []byte) []wire.LogRecord {
	var out []wire.LogRecord
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var r wire.LogRecord
		if json.Unmarshal(sc.Bytes(), &r) == nil && !r.End {
			out = append(out, r)
		}
	}
	return out
}
