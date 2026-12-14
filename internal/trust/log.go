package trust

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// LoadLog reads a log of JSON lines and applies every record in order. A
// missing file is an empty log. A last line with no newline that is not a
// record was cut short by a crash and is ignored (AppendLog drops it).
// Any other line that does not parse or apply is an error naming its line
// and seq; nothing past it is trusted.
//
// A record this build can't read (ErrUpdate: a newer build wrote it) stops
// the log there. LoadLog returns the state and records before it along
// with the error, so the caller can keep what it knows. It must not write
// to the log until displacer is updated.
func LoadLog(path string) (*State, []Record, error) {
	s := NewState()
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("trust: open log: %w", err)
	}
	defer func() { _ = f.Close() }()

	var recs []Record
	rd := bufio.NewReader(f)
	for line := 1; ; line++ {
		b, err := rd.ReadBytes('\n')
		if errors.Is(err, io.EOF) && len(b) == 0 {
			break
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, nil, fmt.Errorf("trust: read log %s: %w", path, err)
		}
		torn := !bytes.HasSuffix(b, []byte("\n"))
		r, err := parseRecord(b)
		if err != nil && torn {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("trust: log %s line %d: %w", path, line, err)
		}
		if err := s.Apply(r); errors.Is(err, ErrUpdate) {
			return s, recs, fmt.Errorf("trust: log %s line %d: %w", path, line, err)
		} else if err != nil {
			return nil, nil, fmt.Errorf("trust: log %s line %d (seq %d): %w", path, line, r.Seq, err)
		}
		recs = append(recs, r)
	}
	return s, recs, nil
}

// parseRecord decodes one line strictly.
func parseRecord(b []byte) (Record, error) {
	var r Record
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&r); err != nil {
		return Record{}, fmt.Errorf("not a record: %w", err)
	}
	if d.More() {
		return Record{}, errors.New("more than one record on a line")
	}
	return r, nil
}

// AppendLog writes r as one line at the end of the log at path, creating
// it with mode 0600, and syncs it to disk. A last line cut short by a
// crash is dropped first, as LoadLog ignores it; a whole record missing
// only its newline gets one. It does not check r: apply it
// to the log's State first.
func AppendLog(path string, r Record) error {
	line, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("trust: encode record %d: %w", r.Seq, err)
	}
	line = append(line, '\n')
	_, statErr := os.Stat(path)
	created := errors.Is(statErr, fs.ErrNotExist)
	if created {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return fmt.Errorf("trust: log directory: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("trust: open log: %w", err)
	}
	if err := repairTail(f); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Seek(0, io.SeekEnd); err != nil {
		_ = f.Close()
		return fmt.Errorf("trust: append to log: %w", err)
	}
	if _, err := f.Write(line); err != nil {
		_ = f.Close()
		return fmt.Errorf("trust: append to log: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("trust: sync log: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("trust: close log: %w", err)
	}
	if created {
		return syncDir(filepath.Dir(path))
	}
	return nil
}

// repairTail makes f end in a newline: a last line without one is given
// one if it is a whole record, and cut off if not.
func repairTail(f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("trust: repair log: %w", err)
	}
	size := info.Size()
	if size == 0 {
		return nil
	}
	start, err := lastLineStart(f, size)
	if err != nil {
		return err
	}
	if start == size {
		return nil
	}
	tail := make([]byte, size-start)
	if _, err := f.ReadAt(tail, start); err != nil {
		return fmt.Errorf("trust: repair log: %w", err)
	}
	if _, err := parseRecord(tail); err == nil {
		if _, err := f.WriteAt([]byte("\n"), size); err != nil {
			return fmt.Errorf("trust: repair log: %w", err)
		}
		return nil
	}
	if err := f.Truncate(start); err != nil {
		return fmt.Errorf("trust: repair log: %w", err)
	}
	return nil
}

// lastLineStart is the offset just past the last newline in f's first
// size bytes, or 0 if there is none.
func lastLineStart(f *os.File, size int64) (int64, error) {
	buf := make([]byte, 4096)
	for end := size; end > 0; {
		n := min(int64(len(buf)), end)
		off := end - n
		if _, err := f.ReadAt(buf[:n], off); err != nil {
			return 0, fmt.Errorf("trust: repair log: %w", err)
		}
		if i := bytes.LastIndexByte(buf[:n], '\n'); i >= 0 {
			return off + int64(i) + 1, nil
		}
		end = off
	}
	return 0, nil
}
